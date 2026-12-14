package agentic_rag

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type graphLookup struct {
	key       string
	request   KgExploreRequest
	result    KgExploreResult
	chunkRefs map[[2]string]int
}

func (r *EvidenceRegistry) recordGraphLookup(request KgExploreRequest, result KgExploreResult) {
	if r == nil || len(result.Matches) == 0 {
		return
	}
	signature := request
	signature.Page = 0
	signature.PageSize = 0
	signature.RelationPage = 0
	signature.RelationPageSize = 0
	signature.DatasetIDs = slices.Sorted(slices.Values(request.DatasetIDs))
	signature.DocScope = slices.Sorted(slices.Values(request.DocScope))
	key, _ := json.Marshal(signature)
	refs := make(map[[2]string]int, len(result.Passages))
	for _, passage := range result.Passages {
		if passage.ChunkID != "" {
			refs[[2]string{passage.DatasetID, passage.ChunkID}] = r.Stamp(passage.ChunkID)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.graphLookups = append(r.graphLookups, graphLookup{
		key: string(key), request: request, result: result, chunkRefs: refs,
	})
}

type graphFallbackScope struct {
	match    GraphMatch
	names    []string
	refs     map[string]int
	edgeRefs map[[3]string]int
}

func renderGraphReviewFallback(reg *EvidenceRegistry, question string) string {
	chinese := strings.ContainsFunc(question, func(r rune) bool { return unicode.Is(unicode.Han, r) })
	var lookups []graphLookup
	if reg != nil {
		reg.mu.Lock()
		lookups = slices.Clone(reg.graphLookups)
		reg.mu.Unlock()
	}
	for i := len(lookups) - 1; i >= 0; i-- {
		last := lookups[i]
		scopes := collectGraphFallbackScopes(lookups, last.key)
		if len(scopes) != 0 {
			return renderGraphFallbackScopes(last.request, scopes, chinese)
		}
	}
	if chinese {
		return "原文核对未完成，本轮图谱结论暂无法确认。"
	}
	return "Source verification did not finish, and this turn has no confirmed graph result."
}

func collectGraphFallbackScopes(lookups []graphLookup, key string) []graphFallbackScope {
	var scopes []graphFallbackScope
	indexes := make(map[[2]string]int)
	for _, lookup := range lookups {
		if lookup.key != key {
			continue
		}
		for _, match := range lookup.result.Matches {
			if match.Status != "ok" && match.Status != "partial" {
				continue
			}
			if len(match.Names) == 0 && match.NeighborCount == nil {
				continue
			}
			scopeKey := [2]string{match.DatasetID, match.TemplateID}
			index, found := indexes[scopeKey]
			if !found {
				index = len(scopes)
				indexes[scopeKey] = index
				scopes = append(scopes, graphFallbackScope{refs: make(map[string]int), edgeRefs: make(map[[3]string]int)})
			}
			scope := &scopes[index]
			scope.match = match
			for _, name := range match.Names {
				if !slices.Contains(scope.names, name) {
					scope.names = append(scope.names, name)
				}
			}
			for _, edge := range match.Relations {
				for _, id := range edge.SourceChunkIDs {
					if ref, found := lookup.chunkRefs[[2]string{match.DatasetID, id}]; found && ref >= 0 {
						scope.edgeRefs[[3]string{edge.From, edge.To, edge.Type}] = ref
						for _, name := range []string{edge.From, edge.To} {
							if _, exists := scope.refs[name]; !exists {
								scope.refs[name] = ref
							}
						}
						break
					}
				}
			}
		}
	}
	return scopes
}

func renderGraphFallbackScopes(request KgExploreRequest, scopes []graphFallbackScope, chinese bool) string {
	var answer strings.Builder
	for i, scope := range scopes {
		if len(scopes) > 1 {
			if chinese {
				fmt.Fprintf(&answer, "**图谱 %d**\n\n", i+1)
			} else {
				fmt.Fprintf(&answer, "**Graph %d**\n\n", i+1)
			}
		}
		match := scope.match
		if request.Operation == "path" {
			if chinese {
				answer.WriteString("图谱中找到的路径\n\n")
			} else {
				answer.WriteString("Path found in the graph\n\n")
			}
			fmt.Fprintln(&answer, strings.Join(match.Names, " → "))
			for _, edge := range match.Relations {
				fmt.Fprintf(&answer, "- %s → %s", edge.From, edge.To)
				if ref, ok := scope.edgeRefs[[3]string{edge.From, edge.To, edge.Type}]; ok {
					fmt.Fprintf(&answer, " [ID:%d]", ref)
				}
				answer.WriteByte('\n')
			}
			answer.WriteByte('\n')
			continue
		}

		label := "相关实体"
		if request.EntityType == "person" {
			label = "相关人物"
		} else if request.EntityType != "" {
			label += "（" + request.EntityType + "）"
		}
		if request.Operation == "common" {
			label = "共同" + label
		}
		if match.NeighborCount != nil {
			if chinese {
				subject := request.Entity
				if request.Target != "" {
					subject += "和" + request.Target
				}
				fmt.Fprintf(&answer, "图谱确认%s的%s共 **%d** 个。\n\n", subject, label, *match.NeighborCount)
			} else {
				fmt.Fprintf(&answer, "The graph confirms **%d** matching entities.\n\n", *match.NeighborCount)
			}
			if request.Operation != "count" && len(scope.names) < *match.NeighborCount {
				if chinese {
					fmt.Fprintf(&answer, "本轮已查到其中 %d 个的名称。\n\n", len(scope.names))
				} else {
					fmt.Fprintf(&answer, "This turn retrieved %d of their names.\n\n", len(scope.names))
				}
			}
		} else if chinese {
			answer.WriteString("图谱确认了以下部分结果，完整数量尚未确认。\n\n")
		} else {
			answer.WriteString("The graph confirms these partial results. The full count is unknown.\n\n")
		}
		if request.Operation == "count" && match.NeighborCount != nil {
			continue
		}
		for _, name := range slices.Sorted(slices.Values(scope.names)) {
			fmt.Fprintf(&answer, "- %s", name)
			if ref, ok := scope.refs[name]; ok {
				fmt.Fprintf(&answer, " [ID:%d]", ref)
			}
			answer.WriteByte('\n')
		}
		answer.WriteByte('\n')
	}
	if chinese {
		answer.WriteString("原文核对未完成。带引文编号的条目可打开已定位的原文，其余条目仅确认了图谱关联。草稿里的情节和关系解释未经核对，已省略。")
	} else {
		answer.WriteString("Source verification did not finish. Entries without citations still need their passages checked. Unverified narrative and interpretations are omitted.")
	}
	return strings.TrimSpace(answer.String())
}
