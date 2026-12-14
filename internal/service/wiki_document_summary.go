package service

import (
	"context"
	"encoding/json"

	"ragflow/internal/dao"
	"ragflow/internal/engine/types"
	"ragflow/internal/ingestion/component/knowledge_compiler/wiki"
)

// WikiSummaryDocument is a document entry in the Wiki summary tab.
type WikiSummaryDocument struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	HasSummary bool   `json:"has_summary"`
}

// ListWikiSummaryDocuments lists active documents and looks up summary availability
// for a whole page in one index request.
func (s *DatasetArtifactService) ListWikiSummaryDocuments(ctx context.Context, tenantID, datasetID, keywords string, page, pageSize int) ([]WikiSummaryDocument, int64, error) {
	documents, total, err := dao.NewDocumentDAO().ListActiveDocumentNames(ctx, dao.DB, datasetID, keywords, (page-1)*pageSize, pageSize)
	if err != nil {
		return nil, 0, err
	}
	items := make([]WikiSummaryDocument, 0, len(documents))
	if len(documents) == 0 {
		return items, total, nil
	}
	ids := make([]string, 0, len(documents))
	for _, doc := range documents {
		ids = append(ids, doc.ID)
	}
	rows, err := s.searchWikiDocumentSummaries(ctx, tenantID, datasetID, ids, []string{"doc_id"})
	if err != nil {
		return nil, 0, err
	}
	available := make(map[string]bool, len(rows))
	for _, row := range rows {
		available[firstStringValue(row["doc_id"])] = true
	}
	for _, doc := range documents {
		name := ""
		if doc.Name != nil {
			name = *doc.Name
		}
		items = append(items, WikiSummaryDocument{ID: doc.ID, Name: name, HasSummary: available[doc.ID]})
	}
	return items, total, nil
}

// GetWikiDocumentSummary returns the latest document summary, or nil if it
// has not been generated.
func (s *DatasetArtifactService) GetWikiDocumentSummary(ctx context.Context, tenantID, datasetID, documentID string) (*wiki.DocumentSummary, error) {
	rows, err := s.searchWikiDocumentSummaries(ctx, tenantID, datasetID, []string{documentID}, []string{"content_with_weight"})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	var summary wiki.DocumentSummary
	if err := json.Unmarshal([]byte(types.WikiPageContent(rows[0])), &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}

func (s *DatasetArtifactService) searchWikiDocumentSummaries(ctx context.Context, tenantID, datasetID string, documentIDs, fields []string) ([]map[string]any, error) {
	rows, _, err := s.searchCompiled(ctx, tenantID, datasetID, map[string]any{
		"type_kwd":  []string{types.WikiDocumentSummaryType},
		"scope_kwd": []string{"doc"},
		"doc_id":    documentIDs,
	}, fields, 0, len(documentIDs), nil)
	return rows, err
}
