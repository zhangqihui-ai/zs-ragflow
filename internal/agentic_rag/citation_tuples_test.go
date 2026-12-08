package agentic_rag

import "testing"

func TestResolveCitationTuplesWithNestedQuotes(t *testing.T) {
	r := NewEvidenceRegistry()
	r.Stamp("chunk")
	for _, answer := range []string{
		`事实(doc: 报告(1).docx, doc_id: d1, [ID:0], snippet: “记录“已验证”后的步骤 1), 见表”)`,
		`事实（doc: 报告（模板）.xlsx, doc_id: d1, [ID:0], snippet: "步骤 1) 已验证"）`,
	} {
		got, ids := ResolveCitations(answer, r, []string{"chunk"})
		if got != "事实[ID:0]" || len(ids) != 1 || ids[0] != "chunk" {
			t.Fatalf("ResolveCitations(%q) = %q, %v", answer, got, ids)
		}
	}
}
