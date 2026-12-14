//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package agentic_rag

import (
	"context"
	"slices"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"go.uber.org/zap"

	"ragflow/internal/common"
	"ragflow/internal/engine"
	enginetypes "ragflow/internal/engine/types"
	"ragflow/internal/service/nav"
)

type compiledCapabilities struct {
	catalog bool
	mindMap bool
	navTree bool
	graph   bool
	wiki    bool
}

var catalogCompilationKinds = []string{"tree", "page_index", "timeline"}

var compiledToolNames = []string{
	navigateTreeToolName, navigateStructureToolName, graphExploreToolName, graphDocOutlineToolName,
	searchWikiToolName, readWikiPageToolName,
}

func (c compiledCapabilities) hasTool(name string) bool {
	switch name {
	case navigateTreeToolName:
		return c.navTree
	case navigateStructureToolName:
		return c.catalog || c.mindMap
	case graphExploreToolName, graphDocOutlineToolName:
		return c.graph
	case searchWikiToolName, readWikiPageToolName:
		return c.wiki
	}
	return false
}

func detectCompiledCapabilities(ctx context.Context, de engine.DocEngine, datasetIDs []string) compiledCapabilities {
	docIDs, _ := resolveDocumentScope(ctx, nil)
	if de == nil || len(datasetIDs) == 0 || (docIDs != nil && len(docIDs) == 0) {
		return compiledCapabilities{}
	}
	indexNames := IndexNamesFor(ctx, datasetIDs)
	hasProduct := func(filter map[string]any) bool {
		if docIDs != nil {
			filter["doc_id"] = docIDs
		}
		res, err := de.Search(ctx, &enginetypes.SearchRequest{
			IndexNames:         indexNames,
			KbIDs:              datasetIDs,
			SelectFields:       []string{"id"},
			Filter:             filter,
			Limit:              1,
			IncludeUnavailable: true,
		})
		if err != nil {
			common.DebugCtx(ctx, "agentic_rag: compiled capability probe failed",
				zap.Strings("datasets", datasetIDs), zap.Error(err))
		}
		return err == nil && res != nil && len(res.Chunks) > 0
	}
	documentStructure := map[string]any{"scope_kwd": "dataset"}
	hasWiki := false
	for _, scope := range wikiScopes(ctx, datasetIDs) {
		if scope.HasPages(ctx, de) {
			hasWiki = true
			break
		}
	}
	return compiledCapabilities{
		catalog: hasProduct(map[string]any{"compile_kwd": catalogCompilationKinds, "knowledge_graph_kwd": []string{"entity", "graph"}, "must_not": documentStructure}),
		mindMap: hasProduct(map[string]any{"compile_kwd": "mind_map", "knowledge_graph_kwd": []string{"entity", "graph"}, "must_not": documentStructure}),
		navTree: hasProduct(map[string]any{"type_kwd": nav.TypeNavDoc}),
		graph:   hasProduct(map[string]any{"compile_kwd": "graph", "knowledge_graph_kwd": []string{"entity", "graph"}}),
		wiki:    hasWiki,
	}
}

func toolsForRun(ctx context.Context, tmpl Template, in Input, de engine.DocEngine) ([]tool.BaseTool, compiledCapabilities) {
	if len(in.Tools) != 0 && !tmpl.strictTools {
		return toolsFor(ctx, tmpl, in.TenantID, in.DatasetIDs, in.Tools), compiledCapabilities{}
	}
	if tmpl.strictTools {
		var capabilities compiledCapabilities
		if slices.ContainsFunc(tmpl.Tools, func(name string) bool {
			return slices.Contains(compiledToolNames, name)
		}) {
			capabilities = detectCompiledCapabilities(ctx, de, in.DatasetIDs)
		}
		if !capabilities.wiki {
			tmpl.Tools = slices.DeleteFunc(slices.Clone(tmpl.Tools), func(name string) bool {
				return name == searchWikiToolName || name == readWikiPageToolName
			})
		}
		return toolsFor(ctx, tmpl, in.TenantID, in.DatasetIDs, in.Tools), capabilities
	}

	capabilities := detectCompiledCapabilities(ctx, de, in.DatasetIDs)
	// Replace the managed names as a group, including when the template falls
	// back to the registry. Explicit per-assistant tool selections bypass this.
	if len(tmpl.Tools) == 0 {
		for name := range toolRegistry() {
			tmpl.Tools = append(tmpl.Tools, name)
		}
		slices.Sort(tmpl.Tools)
	} else {
		tmpl.Tools = slices.Clone(tmpl.Tools)
	}
	tmpl.Tools = slices.DeleteFunc(tmpl.Tools, func(name string) bool {
		return slices.Contains(compiledToolNames, name)
	})
	for _, name := range compiledToolNames {
		if capabilities.hasTool(name) {
			tmpl.Tools = append(tmpl.Tools, name)
		}
	}

	// Prevent toolsFor's empty-list registry fallback after removing unavailable tools.
	tmpl.strictTools = true
	return toolsFor(ctx, tmpl, in.TenantID, in.DatasetIDs, nil), capabilities
}

func compiledToolInstruction(prompt string, names []string, capabilities compiledCapabilities) string {
	var hints []string
	if slices.Contains(names, navigateTreeToolName) {
		hints = append(hints, "- 用 `navigate_tree` 按主题在知识库导航索引中定位文档，取得文档 ID 后再深入阅读。")
	}
	if slices.Contains(names, navigateStructureToolName) {
		if capabilities.catalog {
			hints = append(hints, "- 问题涉及章节、目录或事件顺序时，用 `navigate_structure` 的 catalog 模式定位结构和原文锚点。")
		}
		if capabilities.mindMap {
			hints = append(hints, "- 问题涉及主题分支或概念层级时，用 `navigate_structure` 的 mindmap 模式查看结构。")
		}
		if !capabilities.catalog && !capabilities.mindMap {
			hints = append(hints, "- 用 `navigate_structure` 查看指定文档中与问题相关的编译结构。")
		}
		hints = append(hints, "- 深入查看结构时，可用普通检索取得文档 ID，再通过 doc_id 指定该文档。")
	}
	if slices.Contains(names, graphExploreToolName) {
		hints = append(hints, "- 图谱关系问题优先用 `graph_explore`，从问题中提取实体名称或别名。直接关联用 neighbors，计数用 count，两实体之间的路径用 path，共同关联用 common。只问人物时传 entity_type=person。列举全部关联时使用 page_size=100，按 next_page 续查并保留全部返回名称。只有 complete=true 且返回 neighbor_count 才能报告精确总数，含歧义时先确认实体。图谱未命中可补充原文线索，但不能把原文共现当作图谱关系。")
		hints = append(hints, "- 跨文档的主题归纳先按主题用可用的 Wiki 或原文工具定位资料，必要时用 graph_explore 补充关系证据。日期、数值、条款等普通事实直接检索原文。")
	}

	if slices.Contains(names, graphDocOutlineToolName) {
		hints = append(hints, "- 仅在需要概览单篇文档的主要实体和关系时，用 `graph_doc_outline`。")
	}
	if slices.Contains(names, graphExploreToolName) || slices.Contains(names, graphDocOutlineToolName) {
		hints = append(hints, graphAnswerInstruction)
	}
	hasWikiSearch := slices.Contains(names, searchWikiToolName)
	if hasWikiSearch {
		hints = append(hints, "- 主题概览、人物条目和概念归纳可先用 `search_wiki`，传入简短主题词、人名或别名。条目摘要只用于找线索。")
	}
	if slices.Contains(names, readWikiPageToolName) {
		hints = append(hints, "- 用 `read_wiki_page` 查看相关条目或章节。核对返回的原始文档摘录，只引用确实支持结论的 ref。没有原文依据时转用普通切片检索，仍查不到就说明证据不足。")
		if hasWikiSearch {
			hints = append(hints, "- 用户问某个 Wiki 词条有哪些关联词条或链接页面时，优先用 `search_wiki` 定位条目，再用 `read_wiki_page`（links_only=true）读取已记录的关联。wiki_links 的 count 是去重后的关联词条总数，directed_count 是有向链接总数，包含入链和出链。用户追问一共有多少时，直接使用 count，只有明确问有向链接数量时才使用 directed_count。此前未取得总数时重新调用工具。列出关联词条时先给出 count，再按 link 的 index 逐项编号，每个不同的 page_id 独占一项，即使标题相同或含义相近也要保留。显示同名条目时，用工具给出的 slug 路径标注类别，例如「智能体（概念）」与「智能体（产品实体）」。若类别仍相同，保留完整路径区分。列出全部关联时用 next_offset 继续读取，核对最终条目数等于 count。有可核对的来源时，在列表后单列「词条原文来源」并使用返回的 ref；单条关系只有得到原文直接支持时才单独引用。没有有效 ref 时说明未取得原文来源；结果为空时说明当前范围内没有查到已记录的关联，查询不可用时说明无法确认。正文提到的概念可另列为补充。普通事实、数值和精确措辞仍按原文检索规则处理。")
		}
	}
	if len(hints) == 0 {
		return prompt
	}
	return prompt + "\n\n### 本轮可用的知识产物工具\n" + strings.Join(hints, "\n") +
		"\n按问题选择相关产物工具。依据原文摘录和已有引用编号作答；只有锚点时，用可用的原文阅读工具核对。工具无结果时，回到普通检索。"
}

// datasetsHaveClaims reports whether any bound dataset carries knowledge-compiled
// CLAIM rows (entity_type_kwd="claim").
//
// Claim prefetch needs its own gate: a dataset compiled into a navigation tree or a
// timeline can carry structure rows without evidence rows. Checking for claim
// rows avoids spending retrieval calls when there is nothing to prefetch.
func datasetsHaveClaims(ctx context.Context, datasetIDs []string) bool {
	if len(datasetIDs) == 0 {
		return false
	}
	de := engine.Get()
	if de == nil {
		return false
	}
	indexNames := IndexNamesFor(ctx, datasetIDs)
	res, err := de.Search(ctx, &enginetypes.SearchRequest{
		IndexNames:         indexNames,
		KbIDs:              datasetIDs,
		SelectFields:       []string{"id"},
		Filter:             map[string]interface{}{"entity_type_kwd": []string{navClaimRowType}},
		Limit:              1,
		IncludeUnavailable: true,
	})
	if err != nil || res == nil {
		common.DebugCtx(ctx, "agentic_rag: claim probe failed",
			zap.Strings("indexes", indexNames),
			zap.Strings("datasets", datasetIDs),
			zap.Error(err))
		return false
	}
	return len(res.Chunks) > 0
}

// claimRowsPresent is the claim-prefetch gate; tests replace it.
var claimRowsPresent = datasetsHaveClaims
