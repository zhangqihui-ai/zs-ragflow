package common

import (
	"slices"
	"strings"
)

// ChunkLayouts returns the supported labels in display order.
func ChunkLayouts() []string {
	return []string{"heading", "equation", "list", "code", "quote", "figure"}
}

// MergeChunkLayouts keeps only parser-supplied labels and never mutates shared split inputs.
func MergeChunkLayouts(groups ...[]string) []string {
	var labels []string
	for _, group := range groups {
		for _, raw := range group {
			label := strings.ToLower(strings.TrimSpace(raw))
			switch label {
			case "title":
				label = "heading"
			case "formula":
				label = "equation"
			}
			if slices.Contains(ChunkLayouts(), label) && !slices.Contains(labels, label) {
				labels = append(labels, label)
			}
		}
	}
	return labels
}
