package wiki

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ragflow/internal/ingestion/component/knowledge_compiler/common"
)

func TestDocumentSummaryKeepsSourceLanguageAcrossBatches(t *testing.T) {
	const chineseReply = `{"overview":{"text":"系统通过 API 接入 RAG 服务。","chunk_ids":["1"]},"points":[{"text":"原文列出了 RAG 服务的接入要求。","chunk_ids":["1"]}]}`
	calls, detections, corrections := 0, 0, 0
	chat := chatFunc(func(_ context.Context, req common.ChatRequest) (*common.ChatResponse, error) {
		calls++
		if strings.Contains(req.SystemPrompt, "dominant prose language") {
			detections++
			if !strings.Contains(req.UserPrompt, "Executive summary") ||
				!strings.Contains(req.UserPrompt, "第二部分") ||
				strings.Contains(req.UserPrompt, "Generated English page") {
				t.Fatalf("language detection should sample from the beginning and end of the original document")
			}
			return &common.ChatResponse{Content: `{"language":"zh-Hans"}`}, nil
		}
		for _, required := range []string{"zh-Hans", "概览和所有要点必须用中文", "RAG and API"} {
			if !strings.Contains(req.SystemPrompt, required) {
				t.Fatalf("call %d missing language guidance %q", calls, required)
			}
		}
		switch {
		case calls == 2:
			return &common.ChatResponse{Content: `{"overview":{"text":"The system exposes an API.","chunk_ids":["1"]},"points":[{"text":"The API serves RAG.","chunk_ids":["1"]}]}`}, nil
		case strings.Contains(req.SystemPrompt, "请检查输出"):
			corrections++
		case strings.HasPrefix(req.UserPrompt, "Source 2:"):
			return &common.ChatResponse{Content: strings.ReplaceAll(chineseReply, `["1"]`, `["2"]`)}, nil
		case strings.HasPrefix(req.UserPrompt, "["):
			if !strings.Contains(req.UserPrompt, "通过 API 接入 RAG") {
				t.Fatal("expected cited batch summaries as reduce input")
			}
		default:
			t.Fatalf("unexpected summary call %d", calls)
		}
		return &common.ChatResponse{Content: chineseReply}, nil
	})
	input := common.Inputs{
		DocID: "document",
		Chunks: []common.Chunk{
			{ID: "a", Text: "Executive summary\n第一部分 " + strings.Repeat("系统通过 API 接入 RAG 服务。", 65)},
			{ID: "b", Text: "第二部分 " + strings.Repeat("本节给出系统的建设计划和验收要求。", 65)},
			{ID: "compiled", Text: "Generated English page", Meta: map[string]any{"compile_kwd": "wiki"}},
		},
	}
	product, err := GenerateDocumentSummary(t.Context(), common.Deps{Chat: chat, Tokenizer: refineByteTokenizer{}}, common.Param{Language: "English"}, input)
	if err != nil {
		t.Fatal(err)
	}
	if detections != 1 || corrections != 1 || calls != 5 {
		t.Fatalf("expected one detection, two batches, one correction and one merge, got %d calls (%d detections, %d corrections)", calls, detections, corrections)
	}
	var summary DocumentSummary
	if err := json.Unmarshal([]byte(product.Content), &summary); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary.Overview.Text, "API 接入 RAG") || summary.Overview.ChunkIDs[0] != "a" {
		t.Fatalf("expected Chinese content, original acronyms and a source chunk ID, got %+v", summary.Overview)
	}
}
