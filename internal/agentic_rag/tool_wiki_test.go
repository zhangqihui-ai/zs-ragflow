package agentic_rag

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
	"ragflow/internal/service/wikisearch"
)

type wikiTestEngine struct {
	engine.DocEngine
	rows     []map[string]any
	requests []*types.SearchRequest
}

func (e *wikiTestEngine) Search(_ context.Context, req *types.SearchRequest) (*types.SearchResult, error) {
	e.requests = append(e.requests, req)
	result := &types.SearchResult{}
	for _, row := range e.rows {
		if !slices.Contains(req.KbIDs, stringFromAny(row["kb_id"])) ||
			!slices.Contains(req.IndexNames, stringFromAny(row["index"])) ||
			!matchesWikiFilter(row, req.Filter) {
			continue
		}
		if result.Total >= int64(req.Offset) && len(result.Chunks) < req.Limit {
			result.Chunks = append(result.Chunks, row)
		}
		result.Total++
	}
	return result, nil
}

func matchesWikiFilter(row, filter map[string]any) bool {
	for field, condition := range filter {
		switch field {
		case "or":
			if !slices.ContainsFunc(types.FilterClauses(condition), func(clause map[string]any) bool {
				return matchesWikiFilter(row, clause)
			}) {
				return false
			}
		case "must_not":
			if matchesWikiFilter(row, condition.(map[string]any)) {
				return false
			}
		case "exists":
			if row[condition.(string)] == nil {
				return false
			}
		default:
			if values, ok := condition.([]string); ok {
				matches := slices.Contains(values, stringFromAny(row[field]))
				if rowValues, ok := row[field].([]string); ok {
					matches = slices.ContainsFunc(rowValues, func(value string) bool { return slices.Contains(values, value) })
				}
				if !matches {
					return false
				}
			} else if row[field] != condition {
				return false
			}
		}
	}
	return true
}

func TestWikiSearchReadAndCiteWithinScope(t *testing.T) {
	engine := &wikiTestEngine{rows: []map[string]any{
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "merged", "doc_id": "wiki", "scope_kwd": "dataset", "available_int": 1, "title_kwd": "刘备", "summary_with_weight": "Out-of-scope aggregate", "content_with_weight": "Out-of-scope aggregate", "source_doc_ids": []string{"doc-1"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "page", "doc_id": "doc-1", "scope_kwd": "doc", "available_int": 0, "title_kwd": "刘备", "slug_kwd": "entity/刘备", "entity_type_kwd": "entity", "summary_with_weight": "蜀汉君主", "content_with_weight": "# 生平\n\n即位\n\n# 其他\n\n其他内容", "source_doc_ids": []string{"doc-1"}, "source_chunk_ids": []string{"source", "foreign", "deleted"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "old", "doc_id": "doc-1", "scope_kwd": "doc", "available_int": 0, "title_kwd": "旧条目", "content_with_weight": "失效切片生成的内容", "source_chunk_ids": []string{"deleted"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_section", "id": "section", "parent_kwd": "page", "doc_id": "doc-1", "scope_kwd": "doc", "available_int": 0, "title_kwd": "生平", "content_with_weight": "即位", "source_chunk_ids": []string{"source"}},
		{"index": "ragflow_team", "kb_id": "wiki", "id": "source", "doc_id": "doc-1", "docnm_kwd": "三国演义.txt", "available_int": 1, "content_with_weight": "刘备于成都即皇帝位。"},
		{"index": "ragflow_team", "kb_id": "wiki", "id": "foreign", "doc_id": "doc-2", "available_int": 1, "content_with_weight": "Out-of-scope source"},
	}}
	registry := NewEvidenceRegistry()
	ctx := WithEvidenceRegistry(withDocumentScope(WithDatasetTenants(t.Context(), map[string]string{"wiki": "team"}), []string{"doc-1"}), registry)
	search := &wikiTool{name: searchWikiToolName, datasetIDs: []string{"wiki"}, engine: engine}
	read := &wikiTool{name: readWikiPageToolName, datasetIDs: []string{"wiki"}, engine: engine}

	result, err := search.InvokableRun(ctx, `{"query":"刘备"}`)
	var hits []wikisearch.PageHit
	if err != nil || json.Unmarshal([]byte(result), &hits) != nil || len(hits) != 1 || hits[0].PageID != "page" || strings.Contains(result, "aggregate") {
		t.Fatalf("unexpected search result: %s (%v)", result, err)
	}
	result, err = read.InvokableRun(ctx, `{"dataset_id":"wiki","page_id":"page","section":"生平"}`)
	if err != nil || !strings.Contains(result, "刘备于成都即皇帝位") || !strings.Contains(result, "三国演义.txt") || !strings.Contains(result, `ref="0"`) || strings.Contains(result, "其他内容") || strings.Contains(result, "Out-of-scope") {
		t.Fatalf("unexpected page result: %s (%v)", result, err)
	}
	if id, ok := registry.Resolve(0); !ok || id != "source" {
		t.Fatalf("citation id = %q, ok = %v", id, ok)
	}
	for _, args := range []string{
		`{"dataset_id":"wiki","page_id":"merged"}`,
		`{"dataset_id":"wiki","page_id":"old"}`,
	} {
		got, err := read.InvokableRun(ctx, args)
		if err != nil || got != wikiFallbackNotice {
			t.Fatalf("wanted ordinary search fallback, got %q (%v)", got, err)
		}
	}
	before := len(engine.requests)
	result, _ = read.InvokableRun(ctx, `{"dataset_id":"other-team","page_id":"page"}`)
	if len(engine.requests) != before || strings.Contains(result, "刘备") {
		t.Fatalf("outside dataset reached engine: %s", result)
	}

	capabilities := detectCompiledCapabilities(ctx, engine, []string{"wiki"})
	if !capabilities.hasTool(searchWikiToolName) || !capabilities.hasTool(readWikiPageToolName) {
		t.Fatal("Wiki tools missing for the allowed contribution")
	}
	emptyScope := withDocumentScope(ctx, []string{})
	if detectCompiledCapabilities(emptyScope, engine, []string{"wiki"}).wiki {
		t.Fatal("Wiki tools exposed without allowed documents")
	}
	toolList := Template{Tools: []string{grepChunksToolName, searchWikiToolName}, strictTools: true}
	for _, tc := range []struct {
		ctx  context.Context
		want int
	}{
		{ctx, 2},
		{emptyScope, 1},
	} {
		tools, err := describeAvailableTools(tc.ctx, toolList, []string{"wiki"}, engine)
		if err != nil || len(tools) != tc.want {
			t.Fatalf("scoped tool list = %v (%v), want %d", tools, err, tc.want)
		}
		if tc.want == 2 && (tools[1].Name != searchWikiToolName || !tools[1].CompiledArtifact) {
			t.Fatalf("Wiki search must be highlighted without adding the excluded read tool: %v", tools)
		}
	}
}

func TestWikiReadRecordedLinks(t *testing.T) {
	de := &wikiTestEngine{rows: []map[string]any{
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "compile_kwd": "wiki", "entity_type_kwd": "entity", "id": "gateway", "doc_id": "allowed", "title_kwd": "API 网关系统", "slug_kwd": "entity/system/网关", "content_with_weight": "正文提及 DeepSeek。", "outlinks_kwd": []string{"entity/quota", "entity/forbidden", "entity/missing", "entity/system/网关"}, "related_kb_pages_kwd": []string{"entity/quota", "concept/quota"}, "source_chunk_ids": []string{"original", "excluded-chunk", "deleted"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "quota", "doc_id": "allowed", "title_kwd": "配额", "slug_kwd": "entity/quota", "outlinks_kwd": []string{"entity/system/网关"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "quota-concept", "doc_id": "allowed", "title_kwd": "配额", "slug_kwd": "concept/quota", "outlinks_kwd": []string{"entity/system/网关"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "hidden", "doc_id": "excluded", "title_kwd": "范围外词条", "slug_kwd": "entity/forbidden", "outlinks_kwd": []string{"entity/system/网关"}},
		{"index": "ragflow_team", "kb_id": "wiki", "type_kwd": "wiki_page", "id": "standalone", "doc_id": "allowed", "title_kwd": "独立词条", "slug_kwd": "entity/standalone"},
		{"index": "ragflow_team", "kb_id": "other", "type_kwd": "wiki_page", "id": "other", "doc_id": "allowed", "title_kwd": "外部知识库", "slug_kwd": "entity/missing"},
		{"index": "ragflow_team", "kb_id": "wiki", "id": "original", "doc_id": "allowed", "available_int": 1, "docnm_kwd": "建设方案", "content_with_weight": "API 网关系统统一接入模型。"},
		{"index": "ragflow_team", "kb_id": "wiki", "id": "excluded-chunk", "doc_id": "excluded", "available_int": 1, "content_with_weight": "越界原文"},
	}}
	registry := NewEvidenceRegistry()
	ctx := WithEvidenceRegistry(withDocumentScope(WithDatasetTenants(t.Context(), map[string]string{"wiki": "team"}), []string{"allowed"}), registry)
	read := &wikiTool{name: readWikiPageToolName, datasetIDs: []string{"wiki"}, engine: de}
	result, err := read.InvokableRun(ctx, `{"dataset_id":"wiki","page_id":"gateway","links_only":true}`)
	if err != nil || !strings.Contains(result, `count="2" directed_count="3" outgoing_count="1" incoming_count="2"`) ||
		!strings.Contains(result, `<link index="1" page_id="quota-concept" slug="concept/quota" outgoing="false" incoming="true">配额 (concept/quota)</link>`) ||
		!strings.Contains(result, `<link index="2" page_id="quota" slug="entity/quota" outgoing="true" incoming="true">配额 (entity/quota)</link>`) ||
		!strings.Contains(result, `doc_name="建设方案" ref="0"`) {
		t.Fatalf("unexpected links: %s (%v)", result, err)
	}
	if id, ok := registry.Resolve(0); !ok || id != "original" {
		t.Fatalf("unexpected citation: %q (%t)", id, ok)
	}
	wantWiki := WikiReference{DatasetID: "wiki", PageID: "gateway", PageType: "entity", Slug: "system/网关", Title: "API 网关系统", DocumentID: "allowed"}
	if got := registry.WikiPages("original"); !slices.Equal(got, []WikiReference{wantWiki}) || len(registry.WikiPages("excluded-chunk")) > 0 {
		t.Fatalf("unexpected Wiki source: %+v", got)
	}
	for _, unwanted := range []string{"DeepSeek", "范围外词条", "外部知识库", "entity/missing", "entity/system/网关", "越界原文"} {
		if strings.Contains(result, unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, result)
		}
	}
	result, err = read.InvokableRun(ctx, `{"dataset_id":"wiki","page_id":"standalone","links_only":true}`)
	if err != nil || !strings.Contains(result, `count="0"`) || strings.Contains(result, "ref=") {
		t.Fatalf("expected an empty link list: %s (%v)", result, err)
	}
}

func TestWikiRelationInstructionNeedsBothTools(t *testing.T) {
	for _, names := range [][]string{{searchWikiToolName, readWikiPageToolName}, {searchWikiToolName}, {readWikiPageToolName}, nil} {
		instruction := compiledToolInstruction("base", names, compiledCapabilities{})
		if strings.Contains(instruction, "links_only=true") != (len(names) == 2) {
			t.Fatalf("unexpected relation rule for %v: %s", names, instruction)
		}
	}
}
