package service

import "testing"

func TestFormatAskAnswerUsesOnlyVisibleResolvedCitations(t *testing.T) {
	t.Setenv("RAGFLOW_PUBLIC_BASE_URL", "https://rag.example.com/work")
	answer, citations := formatAskAnswer("<think>private [ID:0]</think>Evidence [ID:1]. Again [ID:1]. Missing [ID:9].",
		[]FormattedChunk{
			{ID: "private", Content: "internal"},
			{ID: "chunk", DatasetID: "kb", DocumentID: "doc", DocumentName: "source", Content: "excerpt"},
		})
	if answer != "Evidence [1]. Again [1]. Missing ." {
		t.Fatalf("answer = %q", answer)
	}
	if len(citations) != 1 || citations[0].Number != 1 || citations[0].ChunkID != "chunk" || citations[0].Excerpt != "excerpt" ||
		citations[0].URL != "https://rag.example.com/work/chunk/parsed/chunks?chunk_id=chunk&doc_id=doc&id=kb" {
		t.Fatalf("citations = %+v", citations)
	}
}
