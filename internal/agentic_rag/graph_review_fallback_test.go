package agentic_rag

import (
	"strings"
	"testing"
)

func TestGraphReviewFallbackRetainsVerifiedPagesAndFlagsMissingSources(t *testing.T) {
	registry := NewEvidenceRegistry()
	request := KgExploreRequest{Operation: "neighbors", Entity: "宋江", EntityType: "person", Page: 2, PageSize: 1}
	total := 3
	addPage := func(name string, sources ...string) {
		registry.recordGraphLookup(request, KgExploreResult{
			Matches: []GraphMatch{{
				DatasetID: "water-margin", TemplateID: "graph", Status: "ok",
				Complete: true, NeighborCount: &total, Page: request.Page,
				Names: []string{name}, Relations: []KgRelation{{From: "宋江", To: name, SourceChunkIDs: sources}},
			}},
			Passages: []KgPassage{{DatasetID: "water-margin", ChunkID: "cited"}},
		})
	}
	addPage("花荣")
	request.Page = 1
	addPage("李逵", "cited")
	answer := renderGraphReviewFallback(registry, "宋江关联的人物都有哪些？")
	for _, want := range []string{"**3**", "其中 2 个", "李逵 [ID:0]", "- 花荣", "原文核对未完成"} {
		if !strings.Contains(answer, want) {
			t.Errorf("expected %q in %q", want, answer)
		}
	}
}
