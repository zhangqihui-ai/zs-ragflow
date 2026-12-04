// Fraction instrumentation tests pin the component-side progress signal:
// the extractor's phase windows stay monotonic across sequential phases,
// extractor jobs report while the queue fills, and the tokenizer's embedding
// batches advance the fraction (cache hits counted as finished work).

package component

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/ingestion/component/progress"
	"ragflow/internal/ingestion/component/schema"
	"ragflow/internal/utility"
)

// fractionRecorder is a concurrency-safe fraction sink, since the extractor
// reports from several goroutines at once.
type fractionRecorder struct {
	mu   sync.Mutex
	seen []fractionObservation
}

func (r *fractionRecorder) context(t *testing.T, component string) context.Context {
	t.Helper()
	ctx := runtime.WithProgressFractionCallback(t.Context(), func(c string, f float64) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.seen = append(r.seen, fractionObservation{c, f})
	})
	return runtime.BindComponentFraction(ctx, component)
}

func (r *fractionRecorder) fractions() []float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]float64, 0, len(r.seen))
	for _, obs := range r.seen {
		out = append(out, obs.fraction)
	}
	return out
}

func TestFractionSplit_HandsOutMonotonicWindows(t *testing.T) {
	split := progress.NewSplit(true, false, true)

	first := split.Take(true)
	skipped := split.Take(false)
	second := split.Take(true)

	if first.Base != 0 || first.Span != 0.5 {
		t.Errorf("first window = %+v, want base 0 span 0.5", first)
	}
	if skipped.Base != 0 || skipped.Span != 0 {
		t.Errorf("disabled window = %+v, want the zero window", skipped)
	}
	if second.Base != 0.5 || second.Span != 0.5 {
		t.Errorf("second window = %+v, want base 0.5 span 0.5", second)
	}

	rec := &fractionRecorder{}
	ctx := rec.context(t, "Extractor:abc")
	first.Report(ctx, 0.5)
	skipped.Report(ctx, 1)
	second.Report(ctx, 1)

	got := rec.fractions()
	want := []float64{0.25, 1}
	if len(got) != len(want) {
		t.Fatalf("fractions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("fraction %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestFractionWindow_ClampsRatio(t *testing.T) {
	rec := &fractionRecorder{}
	ctx := rec.context(t, "Extractor:abc")
	w := progress.Window{Base: 0.5, Span: 0.5}

	w.Report(ctx, -1)
	w.Report(ctx, 2)

	got := rec.fractions()
	if len(got) != 2 || got[0] != 0.5 || got[1] != 1 {
		t.Errorf("fractions = %v, want [0.5 1]", got)
	}
}

func TestExtractorJobsReportBeforeAllJobsCanBeQueued(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pool := utility.NewWorkerPool[extractorJob, struct{}](1, 1,
		func(_ context.Context, job extractorJob) (struct{}, error) { return struct{}{}, job() })
	defer pool.StopWait()
	gate := make(chan struct{})
	blocked := func() error {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	fractions := make(chan float64, 4)
	ctx = runtime.WithProgressFractionCallback(ctx, func(_ string, fraction float64) {
		fractions <- fraction
	})
	ctx = runtime.BindComponentFraction(ctx, "Extractor:abc")
	var messages []string
	ctx = runtime.WithProgressMessageCallback(ctx, func(_ string, message string) {
		messages = append(messages, message)
	})
	done := make(chan error, 1)
	go func() {
		done <- runExtractorJobs(ctx, pool, []extractorJob{func() error { return nil }, blocked, blocked, blocked},
			"Automatic keywords", progress.Window{Base: 0.5, Span: 0.5}, nil)
	}()
	select {
	case fraction := <-fractions:
		if fraction != 0.625 {
			t.Errorf("first fraction = %v, want 0.625", fraction)
		}
	case <-ctx.Done():
		t.Fatal("no progress while the queue was still full")
	}
	close(gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(fractions) != 3 {
		t.Fatalf("expected 3 remaining fractions, got %d", len(fractions))
	}
	for len(fractions) > 1 {
		<-fractions
	}
	if final := <-fractions; final != 1 {
		t.Errorf("final fraction = %v, want 1", final)
	}
	if len(messages) != 2 || !strings.Contains(messages[0], "4 chunks") || !strings.Contains(messages[1], "4/4 chunks processed") {
		t.Errorf("messages = %v", messages)
	}
}

func TestExtractorJobsNoJobsNoFractions(t *testing.T) {
	rec := &fractionRecorder{}
	ctx := rec.context(t, "Extractor:abc")

	if err := runExtractorJobs(ctx, extractorPool, nil, "Automatic keywords", progress.Window{Span: 1}, nil); err != nil {
		t.Fatalf("runExtractorJobs: %v", err)
	}
	if got := rec.fractions(); len(got) != 0 {
		t.Errorf("expected no reports for an empty phase, got %v", got)
	}
}

func TestEmbedChunks_ReportsBatchFractions(t *testing.T) {
	t.Setenv("TOKENIZER_EMBEDDING_BATCH_SIZE", "2")

	comp, stub := withStubEmbedder(t, 4)
	comp.param.Fields = []string{"text"}

	rec := &fractionRecorder{}
	ctx := rec.context(t, "Tokenizer:abc")
	chunks := []schema.ChunkDoc{
		chunkWithID("c1", "alpha"),
		chunkWithID("c2", "beta"),
		chunkWithID("c3", "gamma"),
		chunkWithID("c4", "delta"),
	}

	if _, _, err := comp.embedChunks(ctx, "tenant", "kb", "", chunks, newMemCacheStore()); err != nil {
		t.Fatalf("embedChunks: %v", err)
	}
	if stub.calls.Load() != 2 {
		t.Fatalf("expected 2 embedding batches, got %d", stub.calls.Load())
	}

	got := rec.fractions()
	want := []float64{0.5, 1}
	if len(got) != len(want) {
		t.Fatalf("fractions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("fraction %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestEmbedChunks_CountsCacheHitsAsDone(t *testing.T) {
	t.Setenv("TOKENIZER_EMBEDDING_BATCH_SIZE", "1")

	comp, _ := withStubEmbedder(t, 4)
	comp.param.Fields = []string{"text"}

	warm := []schema.ChunkDoc{chunkWithID("c1", "alpha"), chunkWithID("c2", "beta")}
	store := newMemCacheStore()
	if _, _, err := comp.embedChunks(t.Context(), "tenant", "kb", "", warm, store); err != nil {
		t.Fatalf("warm embedChunks: %v", err)
	}

	rec := &fractionRecorder{}
	ctx := rec.context(t, "Tokenizer:abc")
	chunks := append(append([]schema.ChunkDoc(nil), warm...),
		chunkWithID("c3", "gamma"), chunkWithID("c4", "delta"))

	if _, _, err := comp.embedChunks(ctx, "tenant", "kb", "", chunks, store); err != nil {
		t.Fatalf("embedChunks: %v", err)
	}

	// Two of the four chunks come from the cache, so the first freshly embedded
	// chunk already completes 3/4 of the work.
	got := rec.fractions()
	want := []float64{0.75, 1}
	if len(got) != len(want) {
		t.Fatalf("fractions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("fraction %d = %v, want %v", i, got[i], want[i])
		}
	}
}

// TestEmbedChunks_AllCacheHitsReportsCompletion covers the run where every
// content embedding is a cache hit: the batch loop never executes, so the
// phase has to report its completion separately or it stays silent.
func TestEmbedChunks_AllCacheHitsReportsCompletion(t *testing.T) {
	t.Setenv("TOKENIZER_EMBEDDING_BATCH_SIZE", "1")

	comp, _ := withStubEmbedder(t, 4)
	comp.param.Fields = []string{"text"}

	store := newMemCacheStore()
	chunks := []schema.ChunkDoc{chunkWithID("c1", "alpha"), chunkWithID("c2", "beta")}
	if _, _, err := comp.embedChunks(t.Context(), "tenant", "kb", "", chunks, store); err != nil {
		t.Fatalf("warm embedChunks: %v", err)
	}

	rec := &fractionRecorder{}
	ctx := rec.context(t, "Tokenizer:abc")
	if _, _, err := comp.embedChunks(ctx, "tenant", "kb", "", chunks, store); err != nil {
		t.Fatalf("embedChunks: %v", err)
	}

	got := rec.fractions()
	want := []float64{1}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("fractions = %v, want %v (all-cached work must report completion)", got, want)
	}
}
