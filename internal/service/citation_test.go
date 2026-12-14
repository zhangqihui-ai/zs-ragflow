//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ragflow/internal/agentic_rag"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/entity/models"
)

func TestBuildAgenticReferenceRetainsWebChunkCitations(t *testing.T) {
	for _, answer := range []string{
		"Public facts. [ID:1]",
		"Public facts. [Public source](https://example.com/source)",
		"Public facts. [raw chunk citation]",
	} {
		t.Run(answer, func(t *testing.T) {
			registry := agentic_rag.NewEvidenceRegistry()
			registry.Stamp("uncited-corpus-chunk")
			web := agentic_rag.WebResult{Title: "Public source", URL: "https://example.com/source", Content: "Public facts."}
			registry.StampWebResult(web)
			registry.StampWebResult(agentic_rag.WebResult{URL: "https://example.com/uncited", Content: "Other facts."})
			answer := strings.ReplaceAll(answer, "[raw chunk citation]", "[ID:"+registry.IDs()[1]+"]")
			s := &ChatPipelineService{}
			reference, marked := s.buildAgenticReference(t.Context(), "tenant", []string{"kb"}, answer, registry)
			if !strings.Contains(marked, "[ID:0]") || strings.Contains(marked, "[ID:1]") {
				t.Errorf("citation was not compacted to its reference position: %q", marked)
			}
			chunks, ok := reference["chunks"].([]map[string]interface{})
			if !ok || len(chunks) != 1 {
				t.Fatalf("expected only the cited web chunk: %v", reference)
			}
			chunk := chunks[0]
			if chunk["id"] != registry.IDs()[1] || chunk["document_id"] != web.URL || chunk["document_name"] != web.Title || chunk["content"] != web.Content || chunk["url"] != web.URL {
				t.Errorf("web reference lost its source metadata: %v", chunk)
			}
			aggs, ok := reference["doc_aggs"].([]interface{})
			if !ok || len(aggs) != 1 {
				t.Fatalf("expected one web source card: %v", reference["doc_aggs"])
			}
			agg, ok := aggs[0].(map[string]interface{})
			if !ok || agg["url"] != web.URL || agg["doc_name"] != web.Title || agg["count"] != 1 {
				t.Errorf("web source card lost its URL or snippet count: %v", agg)
			}
		})
	}
}

func TestBuildAgenticReferenceResolvesGroupedHandles(t *testing.T) {
	registry := agentic_rag.NewEvidenceRegistry()
	for index := range 25 {
		registry.StampWebResult(agentic_rag.WebResult{
			URL:     fmt.Sprintf("https://example.com/source/%d", index),
			Content: fmt.Sprintf("Passage %d", index),
		})
	}
	draft := "长坂坡 [ref:12][ref:13]\n义释严颜 [ID:7,9,24]\n葭萌关 [ref:9, ref:31]"
	answer := formatAgenticAnswer(draft, "正在查找原文[ref:20, ref:9][ID:13]。\n\n"+draft)
	service := &ChatPipelineService{}
	reference, marked := service.buildAgenticReference(t.Context(), "tenant", []string{"kb"}, answer, registry)
	want := "<think>正在查找原文。\n\n</think>\n\n长坂坡 [ID:0][ID:1]\n义释严颜 [ID:2][ID:3][ID:4]\n葭萌关 [ID:3]"
	if marked != want {
		t.Fatalf("marked answer = %q, want %q", marked, want)
	}
	handles := []int{12, 13, 7, 9, 24}
	chunks, ok := reference["chunks"].([]map[string]interface{})
	if !ok || len(chunks) != len(handles) {
		t.Fatalf("reference chunks = %v, want %d sources", reference["chunks"], len(handles))
	}
	for index, handle := range handles {
		if want := registry.IDs()[handle]; chunks[index]["id"] != want {
			t.Errorf("chunk %d = %v, want %s", index, chunks[index]["id"], want)
		}
	}
	reference, marked = service.buildAgenticReference(t.Context(), "tenant", []string{"kb"},
		"<think>正在查找原文[ID:20]。</think>\n\n正文漏了引用。", registry)
	if len(reference) != 0 || marked != "<think>正在查找原文。</think>\n\n正文漏了引用。" {
		t.Fatalf("thinking alone must not publish citations: %q, %v", marked, reference)
	}
}

func TestDeduplicateAgenticCitationsAcrossDatasets(t *testing.T) {
	chunks := []map[string]interface{}{
		{"id": "a-longban", "doc_id": "doc-a", "docnm_kwd": "三国演义.txt", "kb_id": "kb-a", "content_with_weight": "长坂坡原文"},
		{"id": "b-longban", "doc_id": "doc-b", "docnm_kwd": "三国演义.txt", "kb_id": "kb-b", "content_with_weight": "长坂坡原文"},
		{"id": "b-hanshui", "doc_id": "doc-b", "docnm_kwd": "三国演义.txt", "kb_id": "kb-b", "content_with_weight": "汉水之战原文"},
		{"id": "a-hanshui", "doc_id": "doc-a", "docnm_kwd": "三国演义.txt", "kb_id": "kb-a", "content_with_weight": "汉水之战原文"},
		{"id": "c-hanshui", "doc_id": "doc-c", "docnm_kwd": "其他出处.txt", "content_with_weight": "汉水之战原文"},
		{"id": "image-a", "doc_id": "doc-a", "docnm_kwd": "三国演义.txt", "content_with_weight": "汉水之战原文", "img_id": "image-1"},
		{"id": "image-b", "doc_id": "doc-b", "docnm_kwd": "三国演义.txt", "content_with_weight": "汉水之战原文", "img_id": "image-2"},
	}
	answer := "长坂坡 [ID:0] [ID:1] [ID:2][ID:3]。\n汉水之战 [3][ID:4]。附图 [ID:5][ID:6]。"
	got, unique := deduplicateAgenticCitations(answer, chunks)
	want := "长坂坡 [ID:0] [ID:1]。\n汉水之战 [ID:1][ID:2]。附图 [ID:3][ID:4]。"
	if got != want {
		t.Fatalf("answer = %q, want %q", got, want)
	}
	wantIDs := []string{"a-longban", "b-hanshui", "c-hanshui", "image-a", "image-b"}
	if len(unique) != len(wantIDs) {
		t.Fatalf("references = %v, want %d chunks", unique, len(wantIDs))
	}
	for index, id := range wantIDs {
		if unique[index]["id"] != id {
			t.Errorf("chunk %d = %v, want %s", index, unique[index]["id"], id)
		}
	}
}

func TestWikiCitationMetadataSurvivesDeduplicationAndHistory(t *testing.T) {
	page := agentic_rag.WikiReference{
		DatasetID: "kb", PageID: "page", PageType: "entity", Slug: "system/网关", Title: "API 网关", DocumentID: "doc",
	}
	other := page
	other.PageID, other.Slug = "page2", "system/平台"
	rows := []map[string]interface{}{
		{"id": "a", "doc_id": "doc", "docnm_kwd": "建设方案", "content_with_weight": "摘录", "wiki_pages": []agentic_rag.WikiReference{page}},
		{"id": "b", "doc_id": "doc", "docnm_kwd": "建设方案", "content_with_weight": "摘录", "wiki_pages": []agentic_rag.WikiReference{page, other}},
	}
	answer, rows := deduplicateAgenticCitations("平台 [ID:0][ID:1]。", rows)
	if answer != "平台 [ID:0]。" || len(rows) != 1 {
		t.Fatalf("unexpected reference consolidation: %q, %v", answer, rows)
	}
	wire, err := json.Marshal(map[string]interface{}{"chunks": chunksFormat(rows)})
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]interface{}
	if err := json.Unmarshal(wire, &stored); err != nil {
		t.Fatal(err)
	}
	reopened := (&ChatSessionService{}).chunksFormat(stored)
	pages, ok := reopened[0]["wiki_pages"].([]interface{})
	if !ok || len(pages) != 2 || pages[0].(map[string]interface{})["slug"] != page.Slug ||
		pages[0].(map[string]interface{})["document_id"] != page.DocumentID ||
		pages[1].(map[string]interface{})["page_id"] != other.PageID || reopened[0]["content"] != "摘录" {
		t.Fatalf("unexpected reopened reference: %v", reopened)
	}
}

func TestGraphCitationMetadataSurvivesDeduplicationAndHistory(t *testing.T) {
	edge := agentic_rag.GraphReference{DatasetID: "kb", TemplateID: "template", Focus: "武松", From: "武松", To: "东平府", Type: "located_in"}
	other := agentic_rag.GraphReference{DatasetID: "kb", TemplateID: "template", Focus: "武松", From: "陈文昭", To: "武松", Type: "related"}
	rows := []map[string]interface{}{
		{"id": "a", "doc_id": "doc", "docnm_kwd": "水浒传", "content_with_weight": "摘录", "graph_relations": []agentic_rag.GraphReference{edge}},
		{"id": "b", "doc_id": "doc", "docnm_kwd": "水浒传", "content_with_weight": "摘录", "graph_relations": []agentic_rag.GraphReference{edge, other}},
	}
	_, rows = deduplicateAgenticCitations("[ID:0][ID:1]", rows)
	raw, err := json.Marshal([]map[string]interface{}{{
		"role": "assistant", "reference": map[string]interface{}{"chunks": chunksFormat(rows)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	payload := (&ChatSessionService{}).buildSessionPayload(
		&entity.ChatSession{Message: raw}, nil, false, dao.ConversationHistoryOptions{IncludeReference: true},
	)
	chunks := payload.Messages[0]["reference"].(map[string]interface{})["chunks"].([]FormattedChunk)
	if len(chunks) != 1 || chunks[0].Content != "摘录" {
		t.Fatalf("unexpected formatted chunks: %+v", chunks)
	}
	relations, ok := chunks[0].GraphRelations.([]interface{})
	if !ok || len(relations) != 2 || relations[0].(map[string]interface{})["template_id"] != "template" ||
		relations[1].(map[string]interface{})["from"] != "陈文昭" {
		t.Fatalf("unexpected historical graph relations: %+v", chunks[0].GraphRelations)
	}
}

func TestAgenticRejectsBareCitationNumbers(t *testing.T) {
	answer := "长坂坡[2][3][17][38]。截江夺阿斗 [4][29]。桂阳[33]。\n" +
		"家住涿县楼桑村。 [ID:0][28]\n越界标记 [999]。\n" +
		"保留引用式链接 [来源][28]。\n" +
		"保留年份 [2024]。保留链接 [2](https://example.com)。保留代码 `arr[2]`。"
	want := "长坂坡。截江夺阿斗。桂阳。\n" +
		"家住涿县楼桑村。 [ID:0]\n越界标记。\n" +
		"保留引用式链接 [来源][28]。\n" +
		"保留年份 [2024]。保留链接 [2](https://example.com)。保留代码 `arr[2]`。"
	if got := stripAgenticBareCitations(answer, 39); got != want {
		t.Fatalf("answer = %q, want %q", got, want)
	}
}

func TestExternalAgenticNumbersResolvedReferencesFromOne(t *testing.T) {
	registry := agentic_rag.NewEvidenceRegistry()
	for i := range 5 {
		registry.StampWebResult(agentic_rag.WebResult{
			URL:     fmt.Sprintf("https://example.com/%d", i),
			Content: fmt.Sprintf("Passage %d", i),
		})
	}
	final := "<think>不发布的草稿 [ID:2]</think>长坂坡 [ID:4][ID:2]。依据 [ID:4]。"
	visible := stripAgenticBareCitations(ExtractVisibleAnswer(final), len(registry.IDs()))
	reference, marked := (&ChatPipelineService{}).buildAgenticReference(t.Context(), "tenant", []string{"kb"}, visible, registry)
	want := "长坂坡 [1][2]。依据 [1]。"
	if got := formatExternalAgenticCitations(marked, reference); got != want {
		t.Fatalf("answer = %q, want %q", got, want)
	}
	chunks, ok := reference["chunks"].([]map[string]interface{})
	if !ok || len(chunks) != 2 || chunks[0]["content"] != "Passage 4" || chunks[1]["content"] != "Passage 2" {
		t.Fatalf("reference order does not match visible numbering: %+v", chunks)
	}
}

func TestAgenticNumericCitationGroupsUseCurrentEvidence(t *testing.T) {
	registry := agentic_rag.NewEvidenceRegistry()
	for ref := range 29 {
		registry.StampWebResult(agentic_rag.WebResult{
			URL: fmt.Sprintf("https://example.com/%d", ref), Content: fmt.Sprintf("Source passage %d", ref),
		})
	}
	answer := "孙刘联盟 [18,27,28,27,999]。隆中对 [27，18]。无对应出处 [99,100]。\n" +
		"保留年份 [2024,2025]。保留链接 [1,2](https://example.org)。保留代码 `a[1,2]`。\n```go\na[1,2]\n```\n"
	marked := normalizeAgenticCitationGroups(answer, len(registry.IDs()), true)
	service := &ChatPipelineService{}
	ref, native := service.buildAgenticReference(t.Context(), "tenant", nil, marked, registry)
	want := "孙刘联盟 [ID:0][ID:1][ID:2]。隆中对 [ID:1][ID:0]。无对应出处。\n" +
		"保留年份 [2024,2025]。保留链接 [1,2](https://example.org)。保留代码 `a[1,2]`。\n```go\na[1,2]\n```\n"
	if native != want {
		t.Fatalf("native answer = %q, want %q", native, want)
	}
	if external := formatExternalAgenticCitations(native, ref); !strings.HasPrefix(external, "孙刘联盟 [1][2][3]。隆中对 [2][1]。") {
		t.Errorf("external answer = %q", external)
	}
	chunks := ref["chunks"].([]map[string]interface{})
	for i, expected := range []int{18, 27, 28} {
		if chunks[i]["content"] != fmt.Sprintf("Source passage %d", expected) {
			t.Errorf("reference %d = %+v", i, chunks[i])
		}
	}
	if hidden := normalizeAgenticCitationGroups("孙刘联盟 [18,27,28]。", len(registry.IDs()), false); hidden != "孙刘联盟。" {
		t.Errorf("quote disabled: %q", hidden)
	}
}

func TestAgenticCitationRepairChecksQuotesAndPreservesAnswer(t *testing.T) {
	answer := "1. **隆中对策**：诸葛亮建议夺取荆州、益州。随后六出祁山。\n\n```go\nfmt.Println(\"ignore this code.\")\n```\n保留剩下的段落。"
	claims := citationRepairClaims(answer)
	if len(claims) != 3 {
		t.Fatalf("claims = %+v, want 3", claims)
	}
	sources := []citationRepairSource{{Ref: 0, Text: "诸葛亮献策，先取荆州，再取西川建立基业。"}}
	response := "```json\n" + `{"matches":[
		{"claim":1,"ref":0,"quote":"先取荆州，再取西川建立基业"},
		{"claim":1,"ref":0,"quote":"先取荆州，再取西川建立基业"},
		{"claim":2,"ref":0,"quote":"诸葛亮六次出征祁山"},
		{"claim":2,"ref":50,"quote":"先取荆州，再取西川建立基业"},
		{"claim":3,"quote":"先取荆州，再取西川建立基业"},
		{"claim":80,"ref":0,"quote":"先取荆州，再取西川建立基业"}
	]}` + "\n```"
	got, err := applyAgenticCitationRepair(answer, claims, sources, response)
	want := strings.Replace(answer, "夺取荆州、益州。", "夺取荆州、益州。 [ID:0]", 1)
	if err != nil || got != want {
		t.Errorf("repair answer = %q, err = %v, want %q", got, err, want)
	}
	for _, empty := range []string{`{"matches":[]}`, `not valid JSON`} {
		if got, _ = applyAgenticCitationRepair(answer, claims, sources, empty); got != answer {
			t.Errorf("repair with %q changed answer: %q", empty, got)
		}
	}
}

func TestAgenticCitationRepairPublishesSourcesAndHonorsDeadline(t *testing.T) {
	t.Setenv(common.EnvAllowAnyHost, "true")
	const passage = "先取荆州，再取西川建立基业"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
			return
		}
		content := fmt.Sprintf(`{"matches":[{"claim":1,"ref":0,"quote":%q}]}`, passage)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{
			"message": map[string]string{"role": "assistant", "content": content},
		}}})
	}))
	defer server.Close()
	registry := agentic_rag.NewEvidenceRegistry()
	registry.StampWebResult(agentic_rag.WebResult{URL: "https://example.org/source", Content: passage})
	answer := "<think>搜索原文</think>\n\n诸葛亮建议先取荆州，再取西川。"
	service := &ChatPipelineService{}
	for _, route := range []string{"ok", "slow"} {
		t.Run(route, func(t *testing.T) {
			ctx := t.Context()
			if route == "slow" {
				deadline, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
				defer cancel()
				ctx = deadline
			}
			driver := models.NewVllmModel(map[string]string{"default": server.URL}, models.URLSuffix{Chat: route})
			chain := []*models.ChatModel{models.NewChatModel(driver, sptr("test-chat"), &models.APIConfig{})}
			reference, marked := service.repairAgenticReference(ctx, "tenant", nil, answer, registry, chain, &models.ChatConfig{})
			if route == "slow" {
				if marked != answer || len(reference) != 0 || ctx.Err() != context.DeadlineExceeded {
					t.Errorf("timed out repair = %q, reference = %v, context = %v", marked, reference, ctx.Err())
				}
				return
			}
			chunks, _ := reference["chunks"].([]map[string]interface{})
			if marked != answer+" [ID:0]" || len(chunks) != 1 || chunks[0]["content"] != passage {
				t.Errorf("repaired answer = %q, chunks = %v", marked, chunks)
			}
		})
	}
}

func TestSentenceSplit_PlainText(t *testing.T) {
	result := sentenceSplit("Hello world. This is a test.")
	if len(result) < 2 {
		t.Errorf("expected at least 2 sentences, got %d: %q", len(result), result)
	}
}

func TestSentenceSplit_Chinese(t *testing.T) {
	result := sentenceSplit("你好世界。这是一个测试。")
	if len(result) < 2 {
		t.Errorf("expected at least 2 sentences, got %d: %q", len(result), result)
	}
}

func TestSentenceSplit_SingleSentence(t *testing.T) {
	result := sentenceSplit("hello world")
	if len(result) != 1 {
		t.Errorf("expected 1 sentence, got %d: %q", len(result), result)
	}
}

func TestSplitAnswer_Basic(t *testing.T) {
	sentences, idx := splitAnswer("Hello world. This is a test.")
	if len(sentences) < 2 {
		t.Errorf("expected >=2, got %d", len(sentences))
	}
	if len(idx) != len(sentences) {
		t.Errorf("idx len %d != sentences len %d", len(idx), len(sentences))
	}
}

func TestSplitAnswer_Empty(t *testing.T) {
	s, i := splitAnswer("")
	if len(s) != 0 || len(i) != 0 {
		t.Errorf("expected empty, got %d, %d", len(s), len(i))
	}
}

func TestSplitAnswer_CodeBlock(t *testing.T) {
	sentences, _ := splitAnswer("Hello. ```code``` World.")
	if len(sentences) < 2 {
		t.Errorf("expected >=2 sentences, got %d", len(sentences))
	}
}

func TestSplitAnswer_ShortSentencesFiltered(t *testing.T) {
	// "Hi" is too short (< 5 chars), should be filtered.
	sentences, _ := splitAnswer("Hi. Hello world and more text here.")
	for _, s := range sentences {
		if len(strings.TrimSpace(s)) < minSentenceLen {
			t.Errorf("short sentence not filtered: %q", s)
		}
	}
}

func TestVecNorm(t *testing.T) {
	if vecNorm([]float64{3, 4}) != 5 {
		t.Error("norm of [3,4] should be 5")
	}
	if vecNorm([]float64{0, 0}) != 0 {
		t.Error("norm of zero vector should be 0")
	}
}

func TestSplitAnswer_Chinese(t *testing.T) {
	sentences, idx := splitAnswer("你好世界。这是一个测试。")
	if len(sentences) < 2 {
		t.Errorf("expected >=2 sentences for Chinese, got %d: %q", len(sentences), sentences)
	}
	if len(idx) != len(sentences) {
		t.Errorf("idx len mismatch: %d vs %d", len(idx), len(sentences))
	}
	for i, s := range sentences {
		if len(s) < minSentenceLen {
			t.Errorf("sentence %d too short: %q", i, s)
		}
		// Each sentence must be valid UTF-8 and end with 。or contain meaningful text.
		if !strings.ContainsAny(s, "。世界测试") && len(s) < 10 {
			t.Errorf("unexpected short sentence without context: %q", s)
		}
	}
}

func TestSplitAnswer_Arabic(t *testing.T) {
	// Arabic: "Hello world. This is a test." in Arabic script
	sentences, _ := splitAnswer("مرحبا بالعالم. هذا اختبار.")
	if len(sentences) == 0 {
		t.Fatal("expected at least 1 sentence for Arabic")
	}
	for _, s := range sentences {
		// Must be valid UTF-8 — no replacement characters or garbled bytes
		if strings.ContainsRune(s, '�') {
			t.Errorf("garbled UTF-8 in Arabic sentence: %q", s)
		}
	}
}

func TestSplitAnswer_Japanese(t *testing.T) {
	sentences, _ := splitAnswer("こんにちは世界。これはテストです。")
	if len(sentences) < 2 {
		t.Errorf("expected >=2 sentences for Japanese, got %d: %q", len(sentences), sentences)
	}
	for _, s := range sentences {
		if strings.ContainsRune(s, '�') {
			t.Errorf("garbled UTF-8 in Japanese sentence: %q", s)
		}
	}
}

func TestSplitAnswer_Korean(t *testing.T) {
	sentences, _ := splitAnswer("안녕하세요 세계. 이것은 테스트입니다.")
	if len(sentences) < 2 {
		t.Errorf("expected >=2 sentences for Korean, got %d: %q", len(sentences), sentences)
	}
	for _, s := range sentences {
		if strings.ContainsRune(s, '�') {
			t.Errorf("garbled UTF-8 in Korean sentence: %q", s)
		}
	}
}

func TestDot(t *testing.T) {
	if dot([]float64{1, 2}, []float64{3, 4}) != 11 {
		t.Error("1*3+2*4 = 11")
	}
}

func TestCosineSimMatrix(t *testing.T) {
	a := [][]float64{{1, 0}, {0, 1}}
	b := [][]float64{{1, 0}, {0.707, 0.707}}
	m := cosineSimMatrix(a, b)
	if math.Abs(m[0][0]-1.0) > 1e-9 {
		t.Errorf("m[0][0] = %f, want 1.0", m[0][0])
	}
	if math.Abs(m[0][1]-0.707) > 1e-3 {
		t.Errorf("m[0][1] = %f", m[0][1])
	}
}

func TestFindCitations(t *testing.T) {
	// Sentence 0 is very similar to chunk 0.
	// Sentence 1 is similar to chunk 1.
	sim := [][]float64{
		{0.9, 0.1},
		{0.1, 0.85},
	}
	cites := findCitations(sim)
	if len(cites) == 0 {
		t.Fatal("expected citations found")
	}
	if c, ok := cites[0]; !ok || len(c) == 0 || c[0] != 0 {
		t.Errorf("sentence 0 should cite chunk 0: %v", cites[0])
	}
	if c, ok := cites[1]; !ok || len(c) == 0 || c[0] != 1 {
		t.Errorf("sentence 1 should cite chunk 1: %v", cites[1])
	}
}

func TestFindCitations_ThresholdDescent(t *testing.T) {
	// All similarities are moderate (0.5) — none above 0.63*0.99=0.62
	// After 0.63*0.8=0.504, still below
	// After 0.504*0.8=0.403, 0.5 > 0.403*0.99=0.399 → found!
	sim := [][]float64{{0.5}}
	cites := findCitations(sim)
	if len(cites) == 0 {
		t.Fatal("expected citations after threshold descent")
	}
}

func TestFindCitations_NoMatch(t *testing.T) {
	sim := [][]float64{{0.1}}
	cites := findCitations(sim)
	if len(cites) != 0 {
		t.Errorf("expected no citations for low similarity")
	}
}

func TestInsertCitationsWithVectors_Happy(t *testing.T) {
	chunks := []SourcedChunk{{ID: "abc123"}, {ID: "def456"}}
	sentences, sIdx := splitAnswer("First sentence is interesting. Second one too.")
	sentenceVecs := [][]float64{{1, 0, 0}, {0, 1, 0}}
	chunkVecs := [][]float64{{1, 0, 0}, {0, 1, 0}}
	answer, cited := InsertCitationsWithVectors(
		"First sentence is interesting. Second one too.",
		chunks, sentenceVecs, chunkVecs, sentences, sIdx)
	if len(cited) == 0 {
		t.Fatal("expected citations")
	}
	// Markers carry the chunk's position in `chunks` (the list the caller returns
	// as the reference), not its chunk id.
	if !strings.Contains(answer, "[ID:0]") {
		t.Errorf("answer should contain [ID:0]: %q", answer)
	}
	if !strings.Contains(answer, "[ID:1]") {
		t.Errorf("answer should contain [ID:1]: %q", answer)
	}
}

func TestInsertCitationsWithVectors_Empty(t *testing.T) {
	answer, cited := InsertCitationsWithVectors("", nil, nil, nil, nil, nil)
	if answer != "" || len(cited) != 0 {
		t.Error("empty input should give empty output")
	}
}

func TestApplyCitations(t *testing.T) {
	chunks := []SourcedChunk{{ID: "c1"}}
	cites := map[int][]int{0: {0}}
	answer, cited := applyCitations("Hello world.", []string{"Hello world."}, []int{0}, cites, chunks)
	if answer != "Hello world. [ID:0]" {
		t.Errorf("got %q", answer)
	}
	if len(cited) != 1 || cited[0] != 0 {
		t.Errorf("cited = %v", cited)
	}
}

// fakeEmbedder implements Embedder with pre-computed vectors.
type fakeEmbedder struct {
	vecs [][]float64
	err  error
}

func (f *fakeEmbedder) Encode(ctx context.Context, texts []string) ([][]float64, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.vecs, nil
}

func TestInsertCitations_Happy(t *testing.T) {
	ctx := t.Context()
	chunks := []SourcedChunk{{ID: "abc123"}, {ID: "def456"}}
	chunkVectors := [][]float64{{1, 0, 0}, {0, 1, 0}}
	embedder := &fakeEmbedder{vecs: [][]float64{{1, 0, 0}, {0, 1, 0}}}
	answer, cited := InsertCitations(ctx, "First sentence. Second sentence here.", chunks, embedder, chunkVectors)
	if len(cited) == 0 {
		t.Fatalf("expected citations, got none. answer=%q", answer)
	}
	if !strings.Contains(answer, "[ID:0]") || !strings.Contains(answer, "[ID:1]") {
		t.Errorf("missing positional [ID:*] markers: %q", answer)
	}
}

func TestInsertCitations_EmptyAnswer(t *testing.T) {
	ctx := t.Context()
	c, _ := InsertCitations(ctx, "", nil, &fakeEmbedder{}, nil)
	if c != "" {
		t.Errorf("empty answer: %q", c)
	}
}

func TestInsertCitations_NoChunks(t *testing.T) {
	ctx := t.Context()
	c, _ := InsertCitations(ctx, "Hello world.", nil, &fakeEmbedder{}, [][]float64{})
	if c != "Hello world." {
		t.Errorf("no chunks should return original: %q", c)
	}
}

func TestInsertCitations_EncodeError(t *testing.T) {
	ctx := t.Context()
	c, _ := InsertCitations(ctx, "Hello world.", []SourcedChunk{{ID: "c1"}}, &fakeEmbedder{err: fmt.Errorf("offline")}, [][]float64{{1, 0}})
	if c != "Hello world." {
		t.Errorf("encode error should return original: %q", c)
	}
}

func TestInsertCitations_EncodeEmpty(t *testing.T) {
	ctx := t.Context()
	c, _ := InsertCitations(ctx, "Hello world.", []SourcedChunk{{ID: "c1"}}, &fakeEmbedder{vecs: [][]float64{}}, [][]float64{{1, 0}})
	if c != "Hello world." {
		t.Errorf("empty encode result should return original: %q", c)
	}
}

func TestCosineSimMatrix_ZeroVectors(t *testing.T) {
	m := cosineSimMatrix([][]float64{{0, 0}}, [][]float64{{1, 2}})
	if m[0][0] != 0 {
		t.Errorf("zero vector sim should be 0: %f", m[0][0])
	}
}

func TestMaxRow(t *testing.T) {
	if maxRow([]float64{1, 3, 2}) != 3 {
		t.Error("max should be 3")
	}
	if maxRow(nil) != 0 {
		t.Error("max of nil should be 0")
	}
}

// TestRepairBadCitationFormats covers the malformed-citation shapes
// RepairBadCitationFormats rewrites to "[ID:N]", including the
// markdown-asterisk-wrapped parenthetical form (**ID:5**) that mirrors Python
// agentic_rag.py:885's re.sub(r"\(\**(ID:\d+)\**\)", r"[\1]", ...).
func TestRepairBadCitationFormats(t *testing.T) {
	cases := []struct{ in, want string }{
		{"(**ID:5**)", "[ID:5]"}, // Python deep-research asterisk form
		{"(*ID: 5*)", "[ID:5]"},  // single star, spaced
		{"(ID:12)", "[ID:12]"},   // plain parenthetical (existing pattern)
		{"[ID: 12]", "[ID:12]"},  // already canonical-ish but spaced
		{"[ref=14] [ref: 15] [ref 16] [ref17]", "[ID:14] [ID:15] [ID:16] [ID:17]"},
		{"ref=18 ref:19 ref20", "[ID:18] [ID:19] [ID:20]"},
		{"[reference 31] prefer=32", "[reference 31] prefer=32"},
		{"https://example.com/?ref=12", "https://example.com/?ref=12"},
		{"Built in 1865 (**ID:1**).", "Built in 1865 [ID:1]."},
		{"plain text no cites", "plain text no cites"},
	}
	for _, c := range cases {
		if got := RepairBadCitationFormats(c.in); got != c.want {
			t.Errorf("RepairBadCitationFormats(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCitationStreamFilterPreservesURLRefQuery(t *testing.T) {
	var filter citationStreamFilter
	got := filter.write("See https://example.com/?ref=") + filter.write("12 now.") + filter.flush()
	if got != "See https://example.com/?ref=12 now." {
		t.Fatalf("URL query parameter changed by citation filtering: %q", got)
	}
}

// -----------------------------------------------------------------------

func TestCitationStreamFilter(t *testing.T) {
	var filter citationStreamFilter
	want := "Answer\n## Heading\n[2024][guide](https://example.com) end"
	got := ""
	for _, delta := range []string{"Answer[", "ID:0][ID:1-", "3][ID:Slot 0](ID: 2)#", "#0", "$", "$\n#", "# Heading\n[2024][guide](https://example.com) end"} {
		got += filter.write(delta)
		if !strings.HasPrefix(want, got) {
			t.Fatalf("stream leaked citation text: %q", got)
		}
	}
	got += filter.flush()
	if got != want {
		t.Fatalf("filtered answer=%q, want %q", got, want)
	}
}

func TestCitationStreamFilterHoldsRefMarkersAcrossDeltas(t *testing.T) {
	var filter citationStreamFilter
	if got := filter.write("Answer [ref="); got != "Answer " {
		t.Fatalf("partial ref marker leaked into stream: %q", got)
	}
	if got := filter.write("14] continues."); got != " continues." {
		t.Fatalf("completed ref marker leaked into stream: %q", got)
	}
}
