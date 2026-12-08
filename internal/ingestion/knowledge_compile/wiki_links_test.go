package knowledge_compile

import (
	"context"
	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
	kccommon "ragflow/internal/ingestion/component/knowledge_compiler/common"
	"reflect"
	"testing"
)

type wikiLinkUpdateEngine struct {
	engine.DocEngine
	rows    []map[string]any
	updates map[string]map[string]interface{}
}

func (e *wikiLinkUpdateEngine) GetType() string { return "elasticsearch" }
func (e *wikiLinkUpdateEngine) Search(_ context.Context, req *types.SearchRequest) (*types.SearchResult, error) {
	field, terms := "", map[string]struct{}{}
	for _, candidate := range []string{"outlinks_kwd", "related_kb_pages_kwd"} {
		if raw, ok := req.Filter[candidate].([]string); ok {
			field = candidate
			for _, term := range raw {
				terms[term] = struct{}{}
			}
			break
		}
	}
	rows := make([]map[string]any, 0)
	for _, source := range e.rows {
		matched := false
		for _, link := range kccommon.MetaStringSlice(source, field) {
			if _, ok := terms[link]; ok {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		row := make(map[string]any, len(req.SelectFields))
		for _, field := range req.SelectFields {
			if value, ok := source[field]; ok {
				row[field] = value
			}
		}
		rows = append(rows, row)
		if len(rows) == req.Limit {
			break
		}
	}
	return &types.SearchResult{Chunks: rows, Total: int64(len(rows))}, nil
}
func (e *wikiLinkUpdateEngine) UpdateChunks(_ context.Context, condition, values map[string]interface{}, _, _ string) error {
	id := condition["id"].(string)
	e.updates[id] = values
	for _, row := range e.rows {
		if row["id"] != id {
			continue
		}
		for key, value := range values {
			row[key] = value
		}
	}
	return nil
}

func TestRemoveMergedWikiLinksToDeletedPages(t *testing.T) {
	engine := &wikiLinkUpdateEngine{
		rows: []map[string]any{{
			"id":                   "page-alpha",
			"content_with_weight":  "[Beta](artifact/kb/entity/beta) and [Gamma](artifact/kb/entity/gamma)",
			"outlinks_kwd":         []string{"entity/beta", "entity/gamma"},
			"related_kb_pages_kwd": []string{"entity/beta", "entity/gamma"},
		}},
		updates: make(map[string]map[string]interface{}),
	}
	w := engineWriter{eng: engine}
	deleted := []kccommon.Product{{Meta: map[string]any{"slug": "entity/beta"}}}
	if err := w.removeMergedWikiLinksToPages(context.Background(), "tenant", "kb", deleted); err != nil {
		t.Fatalf("removeMergedWikiLinksToPages: %v", err)
	}
	update := engine.updates["page-alpha"]
	if got := update["content_with_weight"]; got != "Beta and [Gamma](artifact/kb/entity/gamma)" {
		t.Errorf("content_with_weight = %v, want deleted link rendered as plain text", got)
	}
	for _, field := range []string{"outlinks_kwd", "related_kb_pages_kwd"} {
		if got, want := update[field], []string{"entity/gamma"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", field, got, want)
		}
	}
}
