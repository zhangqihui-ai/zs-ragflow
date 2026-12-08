package common

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/kaptinlin/jsonrepair"
	"ragflow/internal/agent/runtime"
	appcommon "ragflow/internal/common"

	"go.uber.org/zap"
)

// jsonRetryMax is how many times a non-JSON (or otherwise transiently failed)
// LLM reply is retried before GenJSON gives up. The highest-frequency LLM
// integration must not drop a knowledge unit on a single formatting hiccup, so
// a one-off malformed reply triggers a fresh LLM call instead of an immediate
// failure.
const jsonRetryMax = 5

// jsonRetryDelay is the initial exponential-backoff delay between retries.
const jsonRetryDelay = 2 * time.Second

// fencedJSONRE matches a ```json ... ``` or ``` ... ``` fenced block. Models
// frequently wrap JSON in such fences even when JSONMode is requested, which
// previously slipped through as an unparseable "_raw" payload and was silently
// dropped by the extraction parser (a data-loss path). We strip the fence and
// retry before giving up.
var fencedJSONRE = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")

// retryDelayCtxKey carries a test-only override for jsonRetryDelay. Production
// code never sets it, so the real backoff budget is preserved at runtime.
type retryDelayCtxKey struct{}

// WithRetryDelay returns a ctx that makes GenJSON use d as the initial
// exponential-backoff delay instead of jsonRetryDelay. It exists so tests that
// exercise the LLM-failure retry path need not wait out the real ~60s budget
// per failed call. Pass 0 or a negative value to keep the default.
func WithRetryDelay(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, retryDelayCtxKey{}, d)
}

func RetryDelayFromCtx(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(retryDelayCtxKey{}).(time.Duration)
	return d, ok && d > 0
}

// GenJSON dispatches a chat call in JSON mode and parses the response into a
// map. It first tries the raw content, then a fenced ```json ... ``` block the
// model may have wrapped around the JSON, and finally the outermost {...} span
// (handles "Here is the JSON: {...}" prose). A genuine parse failure is
// returned as an error (NOT a silent {"_raw": ...}) so the caller fails loudly
// or retries rather than silently dropping the extraction — the
// highest-frequency LLM integration must not lose knowledge units on a
// formatting hiccup.
// GenJSON asks the model for a JSON reply and parses it. retryMax is an
// optional override for jsonRetryMax: pass 0 to disable retries entirely
// (used where the caller already budgets external calls itself, e.g. the
// entity-merge disambiguator — retrying there would blow through the budget).
func GenJSON(ctx context.Context, chat ChatInvoker, req ChatRequest, retryMax ...int) (map[string]any, error) {
	return genJSON(ctx, chat, req, false, retryMax...)
}

// GenJSONOrArray accepts a homogeneous item array in addition to an object.
func GenJSONOrArray(ctx context.Context, chat ChatInvoker, req ChatRequest, retryMax ...int) (map[string]any, error) {
	return genJSON(ctx, chat, req, true, retryMax...)
}

func genJSON(ctx context.Context, chat ChatInvoker, req ChatRequest, allowArray bool, retryMax ...int) (map[string]any, error) {
	maxRetries := jsonRetryMax
	if len(retryMax) > 0 {
		maxRetries = retryMax[0]
	}
	req.JSONMode = true
	// GenJSON owns retries for both transport failures and malformed JSON. Tell
	// the production ChatInvoker to avoid nested retries.
	req.DisableRetry = true
	var lastErr error
	delay := jsonRetryDelay
	if d, ok := RetryDelayFromCtx(ctx); ok {
		delay = d
	}
	failureReporter := RetryFailureReporter{}
	for attempt := 0; attempt <= maxRetries; attempt++ {
		resp, err := chat.Chat(ctx, req)
		if err != nil {
			// Permanent chat errors (auth, unknown model, context-length,
			// cancelled ctx) cannot succeed on a retry; escape immediately.
			if !appcommon.IsTransientError(err) {
				if message, ok := failureReporter.FailureMessage(attempt+1, maxRetries+1, 0, err, true); ok {
					runtime.ReportProgressMessage(ctx, "Compiler", message)
				}
				return nil, err
			}
			// Transient chat failure (timeout / transport / provider); retry
			// with a fresh LLM call.
			lastErr = err
		} else {
			result, parseErr := parseJSONOutput(ctx, resp, req.JSONOutput, attempt, allowArray)
			if parseErr == nil {
				if message, ok := failureReporter.RecoveryMessage(attempt + 1); ok {
					runtime.ReportProgressMessage(ctx, "Compiler", message)
				}
				return result, nil
			}
			lastErr = parseErr
		}
		if attempt == maxRetries {
			if message, ok := failureReporter.FailureMessage(attempt+1, maxRetries+1, 0, lastErr, true); ok {
				runtime.ReportProgressMessage(ctx, "Compiler", message)
			}
			break
		}
		if message, ok := failureReporter.FailureMessage(attempt+1, maxRetries+1, delay, lastErr, false); ok {
			runtime.ReportProgressMessage(ctx, "Compiler", message)
		}
		appcommon.Info("knowledge_compiler: GenJSON attempt failed, retrying",
			zap.Int("attempt", attempt), zap.Duration("delay", delay),
			zap.Error(lastErr))
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay + time.Duration(rand.Int63n(int64(delay/2)+1))):
			// Jittered backoff so concurrent GenJSON jobs (parallel wiki/plan
			// batches) do not back off in lockstep and pile up on the provider.
		}
		delay *= 2
		if delay > time.Minute {
			delay = time.Minute
		}
	}
	return nil, lastErr
}

func parseJSONOutput(ctx context.Context, resp *ChatResponse, output *JSONOutput, attempt int, allowArray ...bool) (map[string]any, error) {
	if resp == nil {
		return nil, fmt.Errorf("%w: LLM returned no JSON response", ErrInvalidJSONReply)
	}
	if resp.Refused || resp.FinishReason == "content_filter" {
		return nil, ErrJSONExtractionRefused
	}
	if resp.FinishReason == "length" {
		return nil, fmt.Errorf("%w (finish_reason=length)", ErrTruncatedJSONReply)
	}
	content := appcommon.StripThinkTrailing(resp.Content)
	candidates := jsonCandidates(content)
	if repaired, err := RepairJSONText(content); err == nil {
		candidates = append(candidates, repaired)
	}
	for i, candidate := range candidates {
		result, err := tryUnmarshalJSONErr(candidate)
		if err != nil && ((len(allowArray) > 0 && allowArray[0]) || (output != nil && output.AcceptArray)) {
			var items []any
			if arrayErr := json.Unmarshal([]byte(candidate), &items); arrayErr == nil && strings.HasPrefix(strings.TrimSpace(candidate), "[") {
				result, err = map[string]any{"items": items}, nil
			}
		}
		if err != nil {
			// The response body can contain source document content.
			appcommon.Info("knowledge_compiler: GenJSON unparseable candidate",
				zap.Int("attempt", attempt), zap.Int("candidate", i), zap.Int("len", len(candidate)), zap.Error(err))
			continue
		}
		if output != nil {
			if output.Normalize != nil {
				result = output.Normalize(result)
			}
			if err := output.validator.Validate(result); err != nil {
				captureJSONMismatch(ctx, output, resp, attempt+1, err)
				return nil, &JSONSchemaError{Stage: output.Name, Detail: err}
			}
		}
		return result, nil
	}
	return nil, fmt.Errorf("%w (%d bytes): LLM response is not parseable JSON", ErrInvalidJSONReply, len(resp.Content))
}

var (
	ErrInvalidJSONReply      = errors.New("knowledge_compiler: invalid JSON reply")
	ErrTruncatedJSONReply    = errors.New("knowledge_compiler: LLM JSON output was truncated")
	ErrJSONExtractionRefused = errors.New("knowledge_compiler: LLM refused JSON extraction")
	ErrCompilerModelConfig   = errors.New("knowledge_compiler: model configuration error")
)

// JSONSchemaError carries the validator's details separately from the summary.
type JSONSchemaError struct {
	Stage  string
	Detail error
}

func (e *JSONSchemaError) Error() string {
	return fmt.Sprintf("knowledge_compiler: LLM JSON output does not match the %s schema", e.Stage)
}

// GraphJSONAttempt runs one graph extraction call so the batch can select its
// recovery policy. Reject incomplete JSON before repair can drop its tail.
func GraphJSONAttempt(ctx context.Context, chat ChatInvoker, req ChatRequest, attempt int) (map[string]any, error) {
	req.JSONMode, req.DisableRetry = true, true
	resp, err := chat.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp != nil && !resp.Refused && resp.FinishReason != "content_filter" {
		if resp.FinishReason == "length" || incompleteJSON(resp.Content) {
			err := ErrTruncatedJSONReply
			if resp.FinishReason != "" {
				err = fmt.Errorf("%w (finish_reason=%s)", err, resp.FinishReason)
			}
			if req.JSONOutput != nil {
				captureJSONMismatch(ctx, req.JSONOutput, resp, attempt, err)
			}
			return nil, err
		}
	}
	return parseJSONOutput(ctx, resp, req.JSONOutput, attempt-1, true)
}

func incompleteJSON(content string) bool {
	content = appcommon.StripThinkTrailing(content)
	if fenced := fencedJSONRE.FindStringSubmatch(content); len(fenced) == 2 {
		content = fenced[1]
	}
	content = strings.TrimSpace(content)
	start := strings.IndexByte(content, '{')
	if strings.HasPrefix(content, "[") {
		start = 0
	}
	if start < 0 {
		return false
	}
	var raw json.RawMessage
	return errors.Is(json.NewDecoder(strings.NewReader(content[start:])).Decode(&raw), io.ErrUnexpectedEOF)
}

type jsonMismatchCaptureKey struct{}

type jsonMismatchCapture struct {
	path  string
	batch int
}

// WithJSONMismatchCapture records the batch number in the one-shot diagnostic.
func WithJSONMismatchCapture(ctx context.Context, path string, batch int) context.Context {
	return context.WithValue(ctx, jsonMismatchCaptureKey{}, jsonMismatchCapture{path: path, batch: batch})
}

func captureJSONMismatch(ctx context.Context, output *JSONOutput, resp *ChatResponse, attempt int, validationErr error) {
	capture, ok := ctx.Value(jsonMismatchCaptureKey{}).(jsonMismatchCapture)
	if !ok || output.Name != "graph_entities" {
		return
	}
	file, err := os.OpenFile(capture.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		return
	}
	if err == nil {
		err = json.NewEncoder(file).Encode(map[string]any{
			"stage": output.Name, "schema": output.Schema, "batch": capture.batch, "attempt": attempt,
			"finish_reason": resp.FinishReason, "validation_error": validationErr.Error(), "content": resp.Content,
		})
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(capture.path)
		}
	}
	if err != nil {
		appcommon.WarnCtx(ctx, "Compiler JSON mismatch capture failed", zap.Error(err))
		return
	}
	runtime.ReportProgressMessage(ctx, "Compiler", "Captured graph entity JSON mismatch for diagnostics")
}

// RepairJSONText extracts and repairs a JSON object or array from an LLM response.
// It accepts plain JSON, fenced JSON, JSON surrounded by prose, and common
// malformed forms such as trailing commas or unquoted keys. The returned text
// is guaranteed to be a valid JSON object or array.
func RepairJSONText(s string) (string, error) {
	s = appcommon.StripThinkTrailing(s)
	var lastErr error
	for _, candidate := range jsonCandidates(s) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			lastErr = fmt.Errorf("empty JSON candidate")
			continue
		}
		if isJSONObjectOrArray(candidate) {
			return candidate, nil
		}
		repaired, err := jsonrepair.Repair(candidate)
		if err != nil {
			lastErr = err
			continue
		}
		if isJSONObjectOrArray(repaired) {
			return repaired, nil
		}
		lastErr = fmt.Errorf("repaired candidate is not a JSON object or array")
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no JSON candidate")
	}
	return "", lastErr
}

func isJSONObjectOrArray(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 || (s[0] != '{' && s[0] != '[') {
		return false
	}
	return json.Valid([]byte(s))
}

// CompactError produces a bounded, single-line error suitable for progress
// messages. Provider errors may contain credentials, so redact common secret
// fields and API-key-shaped values before exposing the result to users.
func CompactError(err error) string {
	if err == nil {
		return "unknown error"
	}
	const maxLength = 1000
	message := strings.Join(strings.Fields(err.Error()), " ")
	message = errorCredentialRE.ReplaceAllString(message, "$1=[REDACTED]")
	message = errorAPIKeyRE.ReplaceAllString(message, "[REDACTED]")
	if len(message) > maxLength {
		return message[:maxLength] + "..."
	}
	return message
}

var errorCredentialRE = regexp.MustCompile(`(?i)(api[-_ ]?key|access[-_ ]?token|authorization|password|secret)\s*["']?\s*[:=]\s*["']?[^,\s}"']+`)
var errorAPIKeyRE = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]+`)

// jsonCandidates yields progressively "cleaned" versions of an LLM reply that
// may contain JSON: the raw text, a fenced ```json ... ``` block, and the
// outermost {...} span.
func jsonCandidates(s string) []string {
	cands := []string{s}
	if loc := fencedJSONRE.FindStringSubmatch(s); len(loc) == 2 {
		cands = append(cands, loc[1])
	}
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			cands = append(cands, s[i:j+1])
		}
	}
	if i := strings.Index(s, "["); i >= 0 {
		if j := strings.LastIndex(s, "]"); j > i {
			cands = append(cands, s[i:j+1])
		}
	}
	return cands
}

func tryUnmarshalJSONErr(s string) (map[string]any, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty candidate")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return m, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
