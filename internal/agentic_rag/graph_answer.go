package agentic_rag

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type graphPathEdge struct {
	From string `xml:"from,attr"`
	To   string `xml:"to,attr"`
	Type string `xml:"type,attr"`
	Ref  string `xml:"ref,attr"`
}

// renderVerifiedGraphPath uses the stored direction for each arrow. A reverse
// traversal is possible even though the underlying edge points the other way.
func renderVerifiedGraphPath(evidence, question, reviewed string) string {
	const open = `<graph_result operation="path">`
	const close = "</graph_result>"
	start := strings.Index(evidence, open)
	if start < 0 || strings.Count(evidence, open) != 1 || strings.Count(evidence, "<graph_result ") != 1 {
		return reviewed
	}
	body := evidence[start:]
	end := strings.Index(body, close)
	// Structural rows precede the excerpts. A long excerpt may exhaust the
	// evidence digest budget after the full path has already been recorded.
	if passage := strings.Index(body, "<passage "); passage >= 0 && (end < 0 || passage < end) {
		end = passage
	}
	if end < 0 {
		return reviewed
	}
	var result struct {
		Matches []struct {
			Complete bool   `xml:"complete,attr"`
			Status   string `xml:"status,attr"`
			Nodes    []struct {
				Name string `xml:"name,attr"`
			} `xml:"path_node"`
			Edges []graphPathEdge `xml:"relation"`
		} `xml:"match"`
	}
	if err := xml.Unmarshal([]byte(body[:end]+close), &result); err != nil || len(result.Matches) != 1 {
		return reviewed
	}
	match := result.Matches[0]
	if !match.Complete || match.Status != "ok" || len(match.Nodes) != len(match.Edges)+1 {
		return reviewed
	}

	chinese := strings.ContainsFunc(question, func(r rune) bool { return unicode.Is(unicode.Han, r) })
	var answer strings.Builder
	names := make([]string, 0, len(match.Nodes))
	for _, node := range match.Nodes {
		names = append(names, node.Name)
	}
	if chinese {
		fmt.Fprintf(&answer, "最短路径（%d 跳）：%s\n", len(match.Edges), strings.Join(names, " → "))
	} else {
		fmt.Fprintf(&answer, "Shortest path (%d hops): %s\n", len(match.Edges), strings.Join(names, " → "))
	}
	if len(match.Edges) > 0 {
		if chinese {
			answer.WriteString("\n图谱边（按存储方向）\n\n")
		} else {
			answer.WriteString("\nStored edge directions\n\n")
		}
	}
	for i, edge := range match.Edges {
		from, to := names[i], names[i+1]
		reverse := !strings.EqualFold(edge.From, from) && strings.EqualFold(edge.To, from) && strings.EqualFold(edge.From, to)
		fmt.Fprintf(&answer, "- %s → %s", edge.From, edge.To)
		edgeType := strings.ToLower(strings.TrimSpace(edge.Type))
		if !slices.Contains([]string{"", "other", "related", "owns"}, edgeType) {
			fmt.Fprintf(&answer, " (%s)", edge.Type)
		}
		if reverse {
			if chinese {
				answer.WriteString("（路径沿反向边）")
			} else {
				answer.WriteString(" (traversed in reverse)")
			}
		}
		if edge.Ref != "" {
			fmt.Fprintf(&answer, " [ID:%s]", edge.Ref)
		}
		answer.WriteByte('\n')
	}

	// Preserve a separate source-context section from the reviewed draft when the
	// user asked for it. It has already passed the same passage review.
	for _, heading := range []string{"原文补充", "Source context"} {
		for _, line := range strings.Split(reviewed, "\n") {
			label := strings.Trim(strings.TrimSpace(line), "#*:： ")
			if label == heading {
				_, section, _ := strings.Cut(reviewed, line)
				if strings.Contains(section, "[ID:") {
					answer.WriteString("\n" + heading + "\n\n" + strings.TrimSpace(section))
				}
				return strings.TrimSpace(answer.String())
			}
		}
	}
	return strings.TrimSpace(answer.String())
}
