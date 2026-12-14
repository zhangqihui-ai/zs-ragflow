//go:build integration

package service

import (
	"context"
	"os"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/engine"
	"ragflow/internal/server"
)

func TestDocumentWikiPages_Integration(t *testing.T) {
	if err := common.InitLogger("info", common.FileOutput{}, ""); err != nil {
		t.Fatal(err)
	}
	if err := server.Init(os.Getenv("RAGFLOW_TEST_CONFIG")); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := engine.InitDocEngine(ctx); err != nil {
		t.Fatal(err)
	}
	docEngine := engine.Get()
	tenantID, datasetID := common.GenerateUUID(), common.GenerateUUID()
	index := wikiIndexName(tenantID)
	if err := docEngine.CreateChunkStore(ctx, index, datasetID, 1024, "naive", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := docEngine.DropChunkStore(context.Background(), index, datasetID); err != nil {
			t.Errorf("drop test chunk store: %v", err)
		}
	})

	source := wikiIntRow("source", "entity", "topic", "Current document entry", "", "", 0)
	source["doc_id"], source["scope_kwd"], source["available_int"] = "current-doc", "doc", 0
	source["content_with_weight"] = "# Current document body"
	other := wikiIntRow("other", "entity", "other", "Another document entry", "", "", 0)
	other["doc_id"], other["scope_kwd"], other["available_int"] = "other-doc", "doc", 0
	merged := wikiIntRow("merged", "entity", "topic", "Merged entry", "", "", 0)
	merged["doc_id"], merged["source_doc_ids"] = datasetID, []string{"current-doc", "merged-only-doc"}
	merged["content_with_weight"] = "# Merged body"
	rows := []map[string]interface{}{source, other, merged}
	for _, row := range rows {
		row["kb_id"] = datasetID
	}
	if _, err := docEngine.InsertChunks(ctx, rows, index, datasetID, ""); err != nil {
		t.Fatal(err)
	}

	svc := NewDatasetArtifactService()
	for _, test := range []struct{ documentID, title, body string }{
		{"current-doc", "Current document entry", "# Current document body"},
		{"merged-only-doc", "Merged entry", "# Merged body"},
	} {
		items, total, err := svc.ListDocumentWikiPages(ctx, tenantID, datasetID, test.documentID, "", "", "", 1, 30)
		if err != nil || total != 1 || len(items) != 1 || items[0].Title != test.title {
			t.Fatalf("document %s: items = %v, total = %d, error = %v", test.documentID, items, total, err)
		}
		item := items[0]
		detail, err := svc.GetDocumentWikiPage(ctx, tenantID, datasetID, test.documentID, item.PageType, item.Slug)
		if err != nil || detail == nil || detail.ContentMd != test.body {
			t.Fatalf("document %s: detail = %+v, error = %v", test.documentID, detail, err)
		}
	}
	if items, total, err := svc.ListDocumentWikiPages(ctx, tenantID, datasetID, "plain-doc", "", "", "", 1, 30); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("plain document: items = %v, total = %d, error = %v", items, total, err)
	}
	if detail, err := svc.GetDocumentWikiPage(ctx, tenantID, datasetID, "other-doc", "entity", "topic"); err != nil || detail != nil {
		t.Fatalf("another document could read a page it did not contribute to: detail = %+v, error = %v", detail, err)
	}
	for _, test := range []struct {
		documentID, pageID, want string
	}{
		{"current-doc", "source", "# Current document body"},
		{"", "merged", "# Merged body"},
		{"current-doc", "merged", ""},
		{"other-doc", "source", ""},
		{"", "deleted", ""},
	} {
		detail, err := svc.GetWikiCitationPage(ctx, tenantID, datasetID, test.documentID, "entity", "topic", test.pageID)
		if err != nil {
			t.Fatal(err)
		}
		if test.want == "" && detail != nil ||
			test.want != "" && (detail == nil || detail.ContentMd != test.want) {
			t.Errorf("citation for %s in %q: detail = %+v, want %q", test.pageID, test.documentID, detail, test.want)
		}
	}
	if items, total, err := svc.ListWikiPages(ctx, tenantID, datasetID, "", "", "", 1, 30); err != nil || total != 1 || len(items) != 1 || items[0].Title != "Merged entry" {
		t.Fatalf("dataset pages: items = %v, total = %d, error = %v", items, total, err)
	}
}
