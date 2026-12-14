package agentic_rag

import (
	"strings"
	"testing"
)

func TestPathAnswerPreservesStoredEdgeDirections(t *testing.T) {
	evidence := `<graph_result operation="path">
<match complete="true" status="ok">
<path_node name="甲"/><path_node name="乙"/><path_node name="丙"/>
<relation from="乙" to="甲" type="related" ref="2"/>
<relation from="乙" to="丙" type="depends_on" ref="7"/>
</match>
</graph_result>`
	reviewed := "甲 → 乙，因果关联。[ID:2]\n\n**原文补充**\n原文列出了依赖服务。[ID:7]"
	answer := renderVerifiedGraphPath(evidence, "甲和丙怎么相连，请附原文", reviewed)
	for _, want := range []string{"2 跳", "甲 → 乙 → 丙", "乙 → 甲（路径沿反向边） [ID:2]", "乙 → 丙 (depends_on) [ID:7]", "原文列出了依赖服务。[ID:7]"} {
		if !strings.Contains(answer, want) {
			t.Errorf("missing %q in %q", want, answer)
		}
	}
	if strings.Contains(answer, "因果关联") {
		t.Error("unverified draft relation was retained")
	}
}
