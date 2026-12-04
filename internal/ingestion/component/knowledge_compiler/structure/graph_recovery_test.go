package structure

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ragflow/internal/ingestion/component/knowledge_compiler/common"
)

type recoveryChatFunc func(context.Context, common.ChatRequest) (*common.ChatResponse, error)

func (f recoveryChatFunc) Chat(ctx context.Context, req common.ChatRequest) (*common.ChatResponse, error) {
	return f(ctx, req)
}

type wordTokenizer struct{}

func (wordTokenizer) NumTokens(text string) int { return len(strings.Fields(text)) }

func TestGraphRecoverySplitsTruncatedEntitiesAndReusesThemOnRelationFailure(t *testing.T) {
	var stages []string
	rejectRelations := true
	chat := recoveryChatFunc(func(_ context.Context, req common.ChatRequest) (*common.ChatResponse, error) {
		ids := chunkIDsFromPrompt(req.UserPrompt)
		stages = append(stages, req.JSONOutput.Name+":"+strings.Join(ids, ","))
		if req.JSONOutput.Name == "graph_relations" {
			if !strings.Contains(req.SystemPrompt, "Alpha") || !strings.Contains(req.SystemPrompt, "Beta") || len(ids) != 2 {
				t.Fatal("relations must see both entities and the full original batch")
			}
			if rejectRelations {
				return nil, errors.New("API request failed with status 401")
			}
			return &common.ChatResponse{Content: itemsJSON(graphFixtures[0].relations, ids)}, nil
		}
		if len(ids) == 2 {
			return &common.ChatResponse{
				Content:      `{"items":[{"name":"Alpha","type":"letter","description":"unfinished`,
				FinishReason: "stop",
			}, nil
		}
		index := 0
		if ids[0] == "c2" {
			index = 1
		}
		return &common.ChatResponse{Content: itemsJSON([]map[string]any{
			graphFixtures[0].entities[index],
		}, ids)}, nil
	})
	deps := common.Deps{
		Chat: chat, Embed: &hashEmbedder{dim: 16}, Tokenizer: wordTokenizer{},
		TenantID: "tenant", DatasetID: "dataset", GraphCheckpoints: checkpointMemory{}, GraphModelIdentity: "chat/embedding",
	}
	inputs := common.Inputs{
		DocID:           "doc",
		Chunks:          []common.Chunk{{ID: "c1", Text: "Alpha is linked"}, {ID: "c2", Text: "to letter Beta"}},
		VariantSpecific: map[string]any{"parser_config": graphParserConfig()},
	}
	if _, err := Run(t.Context(), deps, testParam(), inputs); err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("expected immediate authentication failure, got %v", err)
	}
	const firstRun = "graph_entities:c1,c2|graph_entities:c1|graph_entities:c2|graph_relations:c1,c2"
	if got := strings.Join(stages, "|"); got != firstRun {
		t.Fatalf("unexpected extraction calls: %s", got)
	}
	rejectRelations = false
	outputs, err := Run(t.Context(), deps, testParam(), inputs)
	if err != nil || len(outputs.Products) != 3 {
		t.Fatalf("retry output count=%d, err=%v", len(outputs.Products), err)
	}
	if got := strings.Join(stages, "|"); got != firstRun+"|graph_relations:c1,c2" {
		t.Fatalf("retry should load checkpointed entities, calls=%s", got)
	}
}

func TestGraphRecoveryRetriesTransientErrorsAndSuppliesSchemaFeedback(t *testing.T) {
	ctx := common.WithRetryDelay(t.Context(), time.Millisecond)
	output, err := common.NewJSONOutput("graph_entities", common.ObjectSchema(map[string]any{
		"items": common.ArraySchema(common.ObjectSchema(map[string]any{"type": map[string]any{"type": "string"}})),
	}))
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	chat := recoveryChatFunc(func(_ context.Context, req common.ChatRequest) (*common.ChatResponse, error) {
		prompts = append(prompts, req.UserPrompt)
		switch len(prompts) {
		case 1, 2:
			return nil, errors.New("API request failed with status 429")
		case 3:
			return &common.ChatResponse{Content: `{"items":[{}]}`}, nil
		default:
			return &common.ChatResponse{Content: `{"items":[{"type":"person"}]}`}, nil
		}
	})
	recovery := &graphExtraction{report: func(string) {}}
	_, err = recovery.generate(ctx, chat, common.ChatRequest{UserPrompt: "source", JSONOutput: output}, "graph batch 1/1 entities")
	if err != nil || len(prompts) != 4 {
		t.Fatalf("attempts=%d, err=%v", len(prompts), err)
	}
	for _, prompt := range prompts[:3] {
		if prompt != "source" {
			t.Fatalf("transient retry changed prompt: %q", prompt)
		}
	}
	if !strings.Contains(prompts[3], `missing properties: ["type"]`) {
		t.Fatalf("missing validation feedback: %q", prompts[3])
	}
}

func TestGraphRecoveryResumesAtMissingSubBatch(t *testing.T) {
	store := graphCheckpoints{store: checkpointMemory{}}
	batch := []common.Chunk{
		{ID: "c1", Text: "first source"},
		{ID: "c2", Text: "second source"},
	}
	var sources []string
	fail := true
	chat := recoveryChatFunc(func(_ context.Context, req common.ChatRequest) (*common.ChatResponse, error) {
		sources = append(sources, req.UserPrompt)
		if strings.Contains(req.UserPrompt, "first") && strings.Contains(req.UserPrompt, "second") {
			return &common.ChatResponse{Content: `{"items":[`, FinishReason: "stop"}, nil
		}
		if fail && strings.Contains(req.UserPrompt, "second") {
			return nil, errors.New("API request failed with status 401")
		}
		return &common.ChatResponse{Content: `{"items":[{"name":"entity"}]}`}, nil
	})
	report := func(string) {}
	parent, _ := PackBatch(batch)
	req := common.ChatRequest{UserPrompt: UserPrompt(parent)}
	first := &graphExtraction{number: 95, total: 107, tokenizer: wordTokenizer{}, checkpoints: store, report: report}
	if _, err := first.extract(t.Context(), chat, req, "entities", UserPrompt, batch, 0); err == nil {
		t.Fatal("expected the second sub-batch to fail")
	}
	fail = false
	sources = nil
	resumed := &graphExtraction{number: 95, total: 107, tokenizer: wordTokenizer{}, checkpoints: store, report: report}
	items, err := resumed.extract(t.Context(), chat, req, "entities", UserPrompt, batch, 0)
	if err != nil || len(items) != 2 || len(sources) != 1 || !strings.Contains(sources[0], "second source") {
		t.Fatalf("resume must only process the missing sub-batch: items=%v, sources=%v, err=%v", items, sources, err)
	}
}
