package structure

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	appcommon "ragflow/internal/common"
	"ragflow/internal/ingestion/component/knowledge_compiler/common"
)

const (
	graphSplitDepth       = 2
	graphBatchCallLimit   = 32
	graphTransportRetries = 2
)

var errGraphBatchCallLimit = errors.New("graph batch model call limit reached")

// graphExtraction owns both extraction stages and their shared call budget.
type graphExtraction struct {
	batch         []common.Chunk
	number, total int
	tokenizer     common.Tokenizer
	checkpoints   graphCheckpoints
	report        func(string)
	calls         int
}

func (g *graphExtraction) extract(ctx context.Context, chat common.ChatInvoker, req common.ChatRequest, stage string, prompt func(string) string, batch []common.Chunk, depth int) ([]map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	packed, ids := PackBatch(batch)
	if len(ids) == 0 {
		return nil, nil
	}
	if depth > 0 {
		req.UserPrompt = prompt(packed)
	}
	// Relation checkpoints depend on the list of known entities in the prompt.
	hash := sha256.Sum256([]byte(req.SystemPrompt + "\x00" + req.UserPrompt))
	key := fmt.Sprintf("extraction:%d:%s:%d:%x", g.number, stage, depth, hash)
	label := fmt.Sprintf("graph batch %d/%d %s", g.number, g.total, stage)
	if depth > 0 {
		label += fmt.Sprintf(" sub-batch (depth %d, %x)", depth, hash[:4])
	}
	var items []map[string]any
	if g.checkpoints.load(ctx, key, &items) {
		g.report(label + ": reused checkpoint")
		return items, nil
	}

	var split bool
	g.checkpoints.load(ctx, key+":split", &split)
	if !split {
		result, err := g.generate(ctx, chat, req, label)
		if err == nil {
			if stage == "relations" {
				items = unwrapItems(result, relationItemFallbackKeys...)
			} else {
				items = unwrapItems(result, entityItemFallbackKeys...)
			}
			if depth > 0 {
				for _, item := range items {
					item["source_chunk_ids"] = payloadChunkIDs(item, ids)
				}
			}
			if err := g.checkpoints.save(ctx, key, items); err != nil {
				return nil, err
			}
			if depth > 0 {
				g.report(fmt.Sprintf("%s: completed with %d items", label, len(items)))
			}
			return items, nil
		}
		if !canSplitGraphReply(err) || depth >= graphSplitDepth {
			return nil, fmt.Errorf("%s: %s: %w", label, graphReplyDetail(err), err)
		}
		g.report(fmt.Sprintf("%s: %s; splitting this batch", label, graphReplyDetail(err)))
	}

	budget := graphBatchTokenLimit >> (depth + 1)
	chunks := make([]common.Chunk, len(batch))
	sourceTokens := 0
	for i, chunk := range batch {
		// PackBatch uses the original position as a fallback ID.
		if strings.TrimSpace(chunk.ID) == "" {
			chunk.ID = fmt.Sprintf("chunk-%d", i+1)
		}
		sourceTokens += g.tokenizer.NumTokens(common.FirstNonEmpty(chunk.Text, chunk.Content))
		chunks[i] = chunk
	}
	if sourceTokens < 2 {
		return nil, fmt.Errorf("%s: cannot split the remaining source text further", label)
	}
	budget = min(budget, (sourceTokens+1)/2)
	chunks, _, err := splitOversizedGraphChunks(chunks, budget, g.tokenizer)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	batches := common.PackBatches(chunks, budget, g.tokenizer)
	if len(batches) < 2 {
		return nil, fmt.Errorf("%s: cannot split the remaining source text further", label)
	}
	if err := g.checkpoints.save(ctx, key+":split", true); err != nil {
		return nil, err
	}
	g.report(fmt.Sprintf("%s: processing %d sub-batches, source budget=%d tokens each", label, len(batches), budget))
	for _, child := range batches {
		results, err := g.extract(ctx, chat, req, stage, prompt, child, depth+1)
		if err != nil {
			return nil, err
		}
		items = append(items, results...)
	}
	return items, g.checkpoints.save(ctx, key, items)
}

func (g *graphExtraction) generate(ctx context.Context, chat common.ChatInvoker, req common.ChatRequest, label string) (map[string]any, error) {
	var result map[string]any
	delay := appcommon.DefaultRetryDelay
	if override, ok := common.RetryDelayFromCtx(ctx); ok {
		delay = override
	}
	call := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if g.calls >= graphBatchCallLimit {
			return fmt.Errorf("%w (%d)", errGraphBatchCallLimit, graphBatchCallLimit)
		}
		g.calls++
		var err error
		result, err = common.GraphJSONAttempt(ctx, chat, req, g.calls)
		return err
	}

	transportRetries := 0
	shouldRetry := func(err error) bool {
		if canSplitGraphReply(err) || errors.Is(err, common.ErrJSONExtractionRefused) ||
			errors.Is(err, common.ErrCompilerModelConfig) ||
			errors.Is(err, errGraphBatchCallLimit) || ctx.Err() != nil ||
			!appcommon.IsTransientError(err) || transportRetries >= graphTransportRetries {
			return false
		}
		g.report(fmt.Sprintf("%s: %s; retrying provider call in %s", label, common.CompactError(err), delay<<transportRetries))
		transportRetries++
		return true
	}
	run := func() error {
		return appcommon.RetryWithBackoff(ctx, graphTransportRetries, delay, call, shouldRetry)
	}
	err := run()
	var schemaErr *common.JSONSchemaError
	if errors.As(err, &schemaErr) || errors.Is(err, common.ErrInvalidJSONReply) {
		detail := graphReplyDetail(err)
		g.report(fmt.Sprintf("%s: %s; retrying once with feedback", label, detail))
		req.UserPrompt += "\n\nThe previous reply failed JSON validation. Correct this issue and return only the complete requested JSON object. Validation issue: " + detail
		err = run()
	}
	return result, err
}

func canSplitGraphReply(err error) bool {
	var schemaErr *common.JSONSchemaError
	return errors.As(err, &schemaErr) || errors.Is(err, common.ErrInvalidJSONReply) || errors.Is(err, common.ErrTruncatedJSONReply)
}

func graphReplyDetail(err error) string {
	var schemaErr *common.JSONSchemaError
	if errors.As(err, &schemaErr) {
		return common.CompactError(schemaErr.Detail)
	}
	return common.CompactError(err)
}
