package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ragflow/internal/dao"
	"ragflow/internal/engine/types"
	"ragflow/internal/ingestion/component/knowledge_compiler/wiki"
)

// WikiIndexEntry is a preview of a Wiki page or a document summary.
type WikiIndexEntry struct {
	WikiPageItem
	DocumentID string `json:"document_id,omitempty"`
}

// WikiIndexSection contains a page of entries and the total matching count.
type WikiIndexSection struct {
	Kind  string           `json:"kind"`
	Items []WikiIndexEntry `json:"items"`
	Total int64            `json:"total"`
}

// ListWikiIndex reads the available Wiki products for a knowledge base.
func (s *DatasetArtifactService) ListWikiIndex(ctx context.Context, tenantID, datasetID, kind, keywords string, page, pageSize int) ([]WikiIndexSection, error) {
	kinds := []string{"summary", "topic", "entity", "concept"}
	if kind != "" {
		kinds = []string{kind}
	}
	sections := make([]WikiIndexSection, 0, len(kinds))
	for _, kind := range kinds {
		if kind == "summary" {
			section, err := s.listWikiIndexSummaries(ctx, tenantID, datasetID, keywords, page, pageSize)
			if err != nil {
				return nil, err
			}
			sections = append(sections, section)
			continue
		}
		items, total, err := s.ListWikiPages(ctx, tenantID, datasetID, kind, "", keywords, page, pageSize)
		if err != nil {
			return nil, err
		}
		entries := make([]WikiIndexEntry, 0, len(items))
		for _, item := range items {
			entries = append(entries, WikiIndexEntry{WikiPageItem: item})
		}
		sections = append(sections, WikiIndexSection{Kind: kind, Items: entries, Total: total})
	}
	return sections, nil
}

func (s *DatasetArtifactService) listWikiIndexSummaries(ctx context.Context, tenantID, datasetID, keywords string, page, pageSize int) (WikiIndexSection, error) {
	const batchSize = 100
	section := WikiIndexSection{Kind: "summary", Items: make([]WikiIndexEntry, 0, pageSize)}
	keywords = strings.ToLower(keywords)
	start := int64(page-1) * int64(pageSize)
	documentsDAO := dao.NewDocumentDAO()
	for offset := 0; ; offset += batchSize {
		documents, total, err := documentsDAO.ListActiveDocumentNames(ctx, dao.DB, datasetID, "", offset, batchSize)
		if err != nil {
			return section, err
		}
		if len(documents) == 0 {
			break
		}
		ids := make([]string, 0, len(documents))
		for _, doc := range documents {
			ids = append(ids, doc.ID)
		}
		rows, err := s.searchWikiDocumentSummaries(ctx, tenantID, datasetID, ids, []string{"doc_id", "content_with_weight"})
		if err != nil {
			return section, err
		}
		summaries := make(map[string]string, len(rows))
		for _, row := range rows {
			id := firstStringValue(row["doc_id"])
			var summary wiki.DocumentSummary
			if err := json.Unmarshal([]byte(types.WikiPageContent(row)), &summary); err != nil {
				return section, fmt.Errorf("read Wiki summary for document %q: %w", id, err)
			}
			summaries[id] = summary.Overview.Text
		}
		for _, doc := range documents {
			overview, exists := summaries[doc.ID]
			if !exists {
				continue
			}
			title := doc.ID
			if doc.Name != nil && *doc.Name != "" {
				title = *doc.Name
			}
			if !strings.Contains(strings.ToLower(title), keywords) && !strings.Contains(strings.ToLower(overview), keywords) {
				continue
			}
			if section.Total >= start && len(section.Items) < pageSize {
				section.Items = append(section.Items, WikiIndexEntry{
					DocumentID:   doc.ID,
					WikiPageItem: WikiPageItem{Title: title, Summary: overview},
				})
			}
			section.Total++
		}
		if int64(offset+len(documents)) >= total {
			break
		}
	}
	return section, nil
}
