package service

import (
	"testing"

	"ragflow/internal/agentic_rag"
)

func TestGraphCountWithIncompleteNeighborhoodOmitsTotal(t *testing.T) {
	seeds := &graphSeeds{
		start: map[string]StructureGraphNode{"gateway": {"name": "Gateway"}},
	}
	match, err := queryGraph(agentic_rag.KgExploreRequest{Operation: "count"}, seeds, true,
		func(string) ([]StructureGraphRelation, bool, error) {
			return []StructureGraphRelation{{"from": "Gateway", "to": "Auth", "type": "depends_on"}}, false, nil
		}, nil)
	if err != nil || match.Complete || match.NeighborCount != nil || match.Status != "partial" || len(match.Names) != 1 {
		t.Fatalf("expected a partial list without an exact count, got %+v, error %v", match, err)
	}
}

func TestGraphNeighborsFiltersBeforeCountingAndPaging(t *testing.T) {
	seeds := &graphSeeds{start: map[string]StructureGraphNode{"leader": {"name": "Leader"}}}
	read := func(string) ([]StructureGraphRelation, bool, error) {
		return []StructureGraphRelation{
			{"from": "Leader", "to": "Camp"},
			{"from": "Leader", "to": "Lin"},
			{"from": "Lin", "to": "Leader"},
			{"from": "Yu", "to": "Leader"},
		}, true, nil
	}
	readTypes := func(names []string) (map[string]bool, bool, error) {
		if len(names) != 3 {
			t.Fatalf("type lookup received %v, want all three endpoints", names)
		}
		return map[string]bool{"lin": true, "yu": true}, true, nil
	}
	request := agentic_rag.KgExploreRequest{Operation: "neighbors", EntityType: "person", Page: 1, PageSize: 1}
	for _, want := range []struct {
		name            string
		relations, next int
	}{{"Lin", 2, 2}, {"Yu", 1, 0}} {
		match, err := queryGraph(request, seeds, true, read, readTypes)
		if err != nil || match.NeighborCount == nil || *match.NeighborCount != 2 ||
			len(match.Names) != 1 || match.Names[0] != want.name ||
			len(match.Relations) != want.relations || match.NextPage != want.next {
			t.Fatalf("page %d: unexpected result %+v, error %v", request.Page, match, err)
		}
		request.Page++
	}
}

func TestGraphRelationPagingIsIndependentOfNeighborPaging(t *testing.T) {
	seeds := &graphSeeds{start: map[string]StructureGraphNode{"leader": {"name": "Leader"}}}
	read := func(string) ([]StructureGraphRelation, bool, error) {
		return []StructureGraphRelation{
			{"from": "Leader", "to": "Lin", "type": "part_of"},
			{"from": "Lin", "to": "Leader", "type": "other"},
			{"from": "Yu", "to": "Leader", "type": "part_of"},
		}, true, nil
	}
	req := agentic_rag.KgExploreRequest{Operation: "neighbors", PageSize: 1}
	preview, err := queryGraph(req, seeds, true, read, nil)
	if err != nil || preview.NextRelationPage != 1 || preview.NextPage != 2 || preview.RelationCount != 3 {
		t.Fatalf("expected independent continuations, got %+v, error %v", preview, err)
	}
	req.RelationPageSize = 1
	req.RelationPage = 2
	page, err := queryGraph(req, seeds, true, read, nil)
	if err != nil || len(page.Names) != 0 || len(page.Relations) != 1 ||
		page.Relations[0].From != "Lin" || page.Relations[0].To != "Leader" || page.NextRelationPage != 3 {
		t.Fatalf("expected second directed edge, got %+v, error %v", page, err)
	}
	req.RelationPage = page.NextRelationPage
	page, err = queryGraph(req, seeds, true, read, nil)
	if err != nil || len(page.Relations) != 1 || page.Relations[0].From != "Yu" || page.NextRelationPage != 0 {
		t.Fatalf("expected third directed edge independent of neighbor page, got %+v, error %v", page, err)
	}
}
