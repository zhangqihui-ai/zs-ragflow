package wikisearch

import (
	"context"
	"slices"
	"strings"

	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
)

// GraphEdge is a directed link between two Wiki page slugs.
type GraphEdge struct {
	From, To string
}

// ReadGraphEdges loads the deduplicated incoming and outgoing Wiki graph edges.
// The caller must have dataset-wide access and resolve the visible endpoints.
func ReadGraphEdges(ctx context.Context, de engine.DocEngine, tenantID, datasetID, slug string) ([]GraphEdge, error) {
	scope := PageScope{TenantID: tenantID, DatasetID: datasetID}
	seen := make(map[GraphEdge]struct{})
	for _, field := range []string{"from_kwd", "to_kwd"} {
		err := scope.scan(ctx, de, types.SearchRequest{
			Filter:       map[string]any{"type_kwd": "wiki_relation", "available_int": 1, field: []string{slug}},
			SelectFields: []string{"id", "kb_id", "from_kwd", "to_kwd"},
		}, func(row map[string]any) {
			edge := GraphEdge{From: firstString(row["from_kwd"]), To: firstString(row["to_kwd"])}
			if scope.allows(row) && edge.From != "" && edge.To != "" && edge.From != edge.To &&
				((field == "from_kwd" && edge.From == slug) || (field == "to_kwd" && edge.To == slug)) {
				seen[edge] = struct{}{}
			}
		})
		if err != nil {
			return nil, err
		}
	}
	edges := make([]GraphEdge, 0, len(seen))
	for edge := range seen {
		edges = append(edges, edge)
	}
	slices.SortFunc(edges, func(a, b GraphEdge) int {
		if order := strings.Compare(a.From, b.From); order != 0 {
			return order
		}
		return strings.Compare(a.To, b.To)
	})
	return edges, nil
}

func (s PageScope) scan(ctx context.Context, de engine.DocEngine, req types.SearchRequest, visit func(map[string]any)) error {
	const pageSize = 512
	req.Limit = pageSize
	req.OrderBy = (&types.OrderByExpr{}).Asc("id")
	for req.Offset = 0; ; req.Offset += pageSize {
		rows, err := s.search(ctx, de, req)
		if err != nil {
			return err
		}
		for _, row := range rows {
			visit(row)
		}
		if len(rows) < pageSize {
			return nil
		}
	}
}
