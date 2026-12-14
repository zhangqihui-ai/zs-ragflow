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
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"go.uber.org/zap"

	"ragflow/internal/common"
)

// graphExploreToolName is the tool the model calls to walk the compiled
// knowledge graph.
const graphExploreToolName = "graph_explore"

const graphAnswerInstruction = `- **图谱关系**：以实际返回的边为准，保留起点、终点和方向。反向可达时说明是沿反向边到达。空类型、other、related 或含义宽泛的边统一写成「直接关联」，不要把它具体化成婚姻、所有权、事件、动机或因果。
- **只问图谱时的输出**：只给结果和边，并把边对应的引用紧跟在该边之后。数量用完整的图谱去重计数，路径按顺序列出经过的边，共同邻居列出两侧的边。仅问关联实体名单时，保留所有已返回的匹配实体，原文引文缺失时说明哪些条目只有图谱关联。要求「解释关系」「逐边说明」「提供引用」仍属于图谱说明，不需要复述引文。输出每条边时，仅写实体、方向、明确的边类型和引用。省略括号、引号和句内的原文故事或推论。
- **另行询问原文情节时**：在回答图谱之后，另起「原文补充」。每句只陈述一条能够直接核对的事实，句末紧跟支持这句话的 [ID:n]。来源只是提议、计划、推测或共现时，保留这个限定。省略无直接证据的事件、身份、先后顺序、动机或因果。段末集中堆放引用不能替代逐句查证。`

const graphExploreToolDescription = `Search the compiled knowledge graph of the bound datasets.
Use neighbors or count with one entity name for direct relationships. Use path with two entity names for a shortest path within max_hops. Use common with two names for shared direct neighbors. Extract exact names or aliases from the question; don't put the whole question in entity or target. Direction is relative to the starting entity (to each entity for common). Omit relation_type unless the question requires a particular stored edge type.
For questions about people, organizations, or other entity categories, pass entity_type (e.g. person for people) to neighbors, common or count. The filter applies to related entities. For a complete list use page_size=100 and follow next_page for the same query until it is absent. Use all returned names. Do not guess relation types or classify names yourself to get the list.
When the answer includes relation details, follow next_relation_page using relation_page and the same filters. For a relation page, the tool returns directed edges and available source refs across all matching neighbors, independently of the name page. Fetch all relation pages when asked for all directions, types or sources. source_status="unavailable" means no original passage resolved for that edge. Never infer an edge from a missing preview.
Use explore with query for exploratory graph context and topic terms; its bounded subgraph is never a total. Use graph_doc_outline only for a document overview. For broader themes combine graph context with Wiki or source text. For ordinary document facts use source-text tools.
Structured results are per dataset and template. ambiguous requires disambiguation; not_found means no confidently matched entity in scope. Only a complete count is an exact total. A path is shortest among matching edges when complete; no_path is bounded by max_hops. Answer counts, paths and neighbors directly from the edges, preserving their stored orientation. Treat other, related and broad labels as generic links. For topology requests, including explain each edge or provide citations, output only the graph result and the reference for each edge. Do not quote, retell or infer a story in parentheses. Add a separate source-context sentence only if the question also explicitly asks for an event or background, and immediately cite the exact passage that states it.`

// graphExploreArgs is the JSON the model sends into InvokableRun.
type graphExploreArgs struct {
	Query            string   `json:"query"`
	Operation        string   `json:"operation"`
	Entity           string   `json:"entity"`
	Target           string   `json:"target"`
	Direction        string   `json:"direction"`
	RelationType     string   `json:"relation_type"`
	EntityType       string   `json:"entity_type"`
	Page             int      `json:"page"`
	PageSize         int      `json:"page_size"`
	RelationPage     int      `json:"relation_page"`
	RelationPageSize int      `json:"relation_page_size"`
	MaxHops          int      `json:"max_hops"`
	DatasetIDs       []string `json:"dataset_ids,omitempty"`
	DocScope         []string `json:"doc_scope,omitempty"`
}

// Rendering caps: a walk can surface hundreds of nodes and the model reads a
// bounded payload, not the whole graph.
const (
	graphExploreMaxEntities  = 40
	graphExploreMaxRelations = 60
	graphExploreMaxPassages  = 6
)

// GraphExploreTool walks the compiled knowledge graph via KgService. It is
// stateless: the tenant and dataset scope are injected at construction from the
// session.
type GraphExploreTool struct {
	tenantID   string
	datasetIDs []string
}

// NewGraphExploreTool returns a GraphExploreTool scoped to the given tenant and
// datasets, implementing eino's runtime.InvokableTool.
func NewGraphExploreTool(tenantID string, datasetIDs []string) *GraphExploreTool {
	return &GraphExploreTool{tenantID: tenantID, datasetIDs: datasetIDs}
}

// Info returns the tool's metadata for the chat model.
func (g *GraphExploreTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	schemaJSON := `{
  "type": "object",
  "properties": {
    "query": {"type": "string", "description": "Search terms for explore. For a theme use short topic or relationship terms."},
    "operation": {"type": "string", "enum": ["explore","neighbors","count","path","common"], "description": "Defaults to explore. Exact graph totals require count."},
    "entity": {"type": "string", "description": "Exact entity name or alias for structured operations."},
    "target": {"type": "string", "description": "Second entity name or alias for path and common."},
    "direction": {"type": "string", "enum": ["both","out","in"], "description": "Defaults to both."},
    "relation_type": {"type": "string", "description": "Optional exact edge type from the graph."},
    "entity_type": {"type": "string", "description": "Stored entity type to filter neighbors, common or count, e.g. person. Applies to the related entities."},
    "page": {"type": "integer", "minimum": 1, "description": "One-based page for neighbors or common. Defaults to 1."},
    "page_size": {"type": "integer", "minimum": 1, "maximum": 100, "description": "Related entities per page for neighbors or common. Defaults to 40."},
    "relation_page": {"type": "integer", "minimum": 1, "description": "One-based directed edge page for neighbors or common, across all matching neighbors. Use next_relation_page to continue."},
    "relation_page_size": {"type": "integer", "minimum": 1, "maximum": 20, "description": "Edges per relation page. Defaults to 12."},
    "max_hops": {"type": "integer", "minimum": 1, "maximum": 4, "description": "Maximum path length; defaults to 3."},
    "dataset_ids": {
      "type": "array",
      "description": "Optional dataset ids to restrict the walk to (at most 10). When omitted, the current conversation's bound datasets are used.",
      "items": { "type": "string" },
      "maxItems": 10
    },
    "doc_scope": {
      "type": "array",
      "description": "Optional document ids to restrict the walk to (at most 10).",
      "items": { "type": "string" },
      "maxItems": 10
    }
  }
}`
	s := &jsonschema.Schema{}
	if err := json.Unmarshal([]byte(schemaJSON), s); err != nil {
		return nil, fmt.Errorf("graph_explore: parse schema: %w", err)
	}
	return &schema.ToolInfo{
		Name:        graphExploreToolName,
		Desc:        graphExploreToolDescription,
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(s),
	}, nil
}

// InvokableRun walks the graph and returns the XML <kg_explore> document.
func (g *GraphExploreTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...einotool.Option) (string, error) {
	return guardedToolRun(ctx, graphExploreToolName, g.invokableRun, argumentsInJSON)
}

func (g *GraphExploreTool) invokableRun(ctx context.Context, argumentsInJSON string) (string, error) {
	var args graphExploreArgs
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		return "", fmt.Errorf("graph_explore: parse arguments: %w", err)
	}
	args.Operation = strings.TrimSpace(args.Operation)
	args.Entity = strings.TrimSpace(args.Entity)
	args.Target = strings.TrimSpace(args.Target)
	if args.Operation == "" {
		args.Operation = "explore"
	}
	query := strings.TrimSpace(args.Query)
	switch args.Operation {
	case "explore":
		if query == "" {
			return "", fmt.Errorf("graph_explore: query is required and must be a non-empty string")
		}
	case "neighbors", "count", "path", "common":
		if args.Entity == "" || ((args.Operation == "path" || args.Operation == "common") && args.Target == "") {
			return "", fmt.Errorf("graph_explore: supply entity and, for path or common, target")
		}
		query = args.Entity
	default:
		return "", fmt.Errorf("graph_explore: unknown operation %q", args.Operation)
	}
	if args.Operation == "neighbors" || args.Operation == "count" {
		args.Target = ""
	}
	if args.Direction != "" && args.Direction != "both" && args.Direction != "in" && args.Direction != "out" {
		return "", fmt.Errorf("graph_explore: direction must be both, in or out")
	}
	if args.MaxHops < 0 || args.MaxHops > 4 {
		return "", fmt.Errorf("graph_explore: max_hops must be between 1 and 4")
	}
	entityType := strings.ToLower(strings.TrimSpace(args.EntityType))
	switch entityType {
	case "人物", "人", "people":
		entityType = "person"
	case "组织", "organization":
		entityType = "org"
	}
	paged := args.Operation == "neighbors" || args.Operation == "common"
	if entityType != "" && !paged && args.Operation != "count" {
		return "", fmt.Errorf("graph_explore: entity_type requires neighbors, common or count")
	}
	if args.Page < 0 || args.PageSize < 0 || args.PageSize > GraphMaxPageSize {
		return "", fmt.Errorf("graph_explore: page must be positive and page_size must be between 1 and %d", GraphMaxPageSize)
	}
	if !paged && (args.Page != 0 || args.PageSize != 0) {
		return "", fmt.Errorf("graph_explore: pagination requires neighbors or common")
	}
	if args.RelationPage < 0 || args.RelationPageSize < 0 || args.RelationPageSize > GraphMaxRelationPageSize {
		return "", fmt.Errorf("graph_explore: invalid relation page or page size")
	}
	if (args.RelationPage != 0 || args.RelationPageSize != 0) && !paged {
		return "", fmt.Errorf("graph_explore: relation pagination requires neighbors or common")
	}
	if args.RelationPageSize > 0 && args.RelationPage == 0 {
		args.RelationPage = 1
	}
	// Entry trace: logged BEFORE the enablement check and the backend call, so
	// the tool-usage gate can tell "never called" from "called and bailed out".
	common.InfoCtx(ctx, "agentic_rag: graph_explore called",
		zap.String("query", query), zap.String("operation", args.Operation), zap.Int("doc_scope", len(args.DocScope)))
	if !navToolEnabled(ctx, graphExploreToolName) {
		// Marked unavailable for this conversation (bound datasets have no
		// compiled knowledge graph): skip the backend and return the same
		// "no graph" note the caller falls back from.
		common.DebugCtx(ctx, "graph_explore: marked unavailable; skipping backend (no compiled knowledge graph)")
		return renderKgExplore(ctx, query, KgExploreResult{GraphAbsent: true}), nil
	}
	datasetIDs, err := resolveDatasetScope(g.datasetIDs, args.DatasetIDs)
	if err != nil {
		return "", fmt.Errorf("graph_explore: %w", err)
	}
	docScope, err := resolveDocumentScope(ctx, args.DocScope)
	if err != nil {
		return "", fmt.Errorf("graph_explore: %w", err)
	}
	if docScope != nil && len(docScope) == 0 {
		return renderKgExplore(ctx, query, KgExploreResult{}), nil
	}
	if len(datasetIDs) == 0 {
		// Bound scope is empty: short-circuit before touching the backend so the
		// tool never reads outside the conversation's allowed datasets.
		return renderKgExplore(ctx, query, KgExploreResult{GraphAbsent: true}), nil
	}

	request := KgExploreRequest{
		TenantID:   g.tenantID,
		DatasetIDs: datasetIDs,
		DocScope:   docScope,
		Query:      query,
		Operation:  args.Operation, Entity: args.Entity, Target: args.Target,
		Direction: args.Direction, RelationType: strings.TrimSpace(args.RelationType), MaxHops: args.MaxHops,
		EntityType: entityType, Page: args.Page, PageSize: args.PageSize,
		RelationPage: args.RelationPage, RelationPageSize: args.RelationPageSize,
	}
	if paged {
		request.Page = max(1, request.Page)
		if request.PageSize == 0 {
			request.PageSize = GraphDefaultPageSize
		}
	}
	result, err := GetKgService().Explore(withDocumentScope(ctx, docScope), request)
	if err != nil {
		return "", fmt.Errorf("graph_explore: %w", err)
	}
	if result.GraphAbsent && len(args.DatasetIDs) == 0 && len(docScope) == 0 {
		// A DATASET-level absence (the scope holds no compiled entity rows at
		// all): disable the tool so the agent stops spending calls on it and
		// falls back to the text tools. An empty walk WITHOUT this flag is a
		// query-level miss (or a walk that found nothing) - rephrasing may
		// still hit, so it must not disable anything.
		markNavToolUnavailable(ctx, graphExploreToolName)
		common.DebugCtx(ctx, "graph_explore: marking unavailable for conversation (no compiled knowledge graph)")
	}
	// Per-call INFO: the tool-usage gate (kg_tool_calls) is read off the server
	// log, so a graph tool that calls the backend without leaving a line here
	// cannot be told from one that was never called.
	common.InfoCtx(ctx, "agentic_rag: graph_explore",
		zap.String("query", query),
		zap.String("operation", args.Operation),
		zap.String("entity_type", entityType), zap.Int("page", request.Page),
		zap.Int("matches", len(result.Matches)),
		zap.Int("datasets", len(datasetIDs)),
		zap.Int("doc_scope", len(docScope)),
		zap.Int("entities", len(result.Entities)),
		zap.Int("relations", len(result.Relations)),
		zap.Int("passages", len(result.Passages)))
	rendered := renderKgExplore(withDocumentScope(ctx, docScope), query, result)
	evidenceRegistryFrom(ctx).recordGraphLookup(request, result)
	return rendered, nil
}

// renderKgExplore serialises one walk result. Passages carry the same `ref`
// handles the locate/deep-read tools stamp, so a fact read from the graph is
// citable exactly like one read from a chunk.
func renderKgExplore(ctx context.Context, query string, result KgExploreResult) string {
	if result.Operation != "" {
		return renderGraphMatches(ctx, result)
	}
	entities := result.Entities
	if len(entities) > graphExploreMaxEntities {
		entities = entities[:graphExploreMaxEntities]
	}
	relations := result.Relations
	if len(relations) > graphExploreMaxRelations {
		relations = relations[:graphExploreMaxRelations]
	}
	passages := result.Passages
	if len(passages) > graphExploreMaxPassages {
		passages = passages[:graphExploreMaxPassages]
	}

	var b strings.Builder
	reg := evidenceRegistryFrom(ctx)
	refs := graphPassageReferences(reg, passages)
	b.WriteString(fmt.Sprintf(
		"<kg_explore query=\"%s\" entities=\"%d\" relations=\"%d\" passages=\"%d\">\n",
		xmlEscape(query), len(entities), len(relations), len(passages)))

	if len(entities) == 0 && len(relations) == 0 {
		if result.GraphAbsent {
			b.WriteString("<note error=\"no compiled knowledge graph\">This dataset has NO compiled knowledge graph (or none in the given scope). graph_explore is unavailable here - do not retry it; use grep_chunks / search_bm25_chunks / search_semantic_chunks / list_chunks instead.</note>\n")
		} else {
			b.WriteString("<note>No compiled-graph entity matched THIS query. The graph may exist - rephrase with the question's own proper nouns (entities, not verbs), or go back to grep_chunks / search_bm25_chunks / search_semantic_chunks.</note>\n")
		}
		b.WriteString("</kg_explore>")
		return b.String()
	}

	b.WriteString("<subgraph>\n")
	for _, e := range entities {
		b.WriteString(fmt.Sprintf("<entity name=\"%s\" type=\"%s\"", xmlEscape(e.Name), xmlEscape(e.Type)))
		if e.Description != "" {
			b.WriteString(fmt.Sprintf(" description=\"%s\"", xmlEscape(truncateRunes(e.Description, 300))))
		}
		b.WriteString("/>\n")
	}
	for _, r := range relations {
		ref := recordGraphEvidence(ctx, reg, refs, r, GraphReference{
			DatasetID: r.DatasetID, TemplateID: r.TemplateID, Focus: r.From,
		})
		fmt.Fprintf(&b, "<relation from=\"%s\" to=\"%s\" type=\"%s\"%s/>\n",
			xmlEscape(r.From), xmlEscape(r.To), xmlEscape(r.Type), ref)
	}
	b.WriteString("</subgraph>\n")

	// Passages are stamped on serve so a citation names a handle the model saw.
	for _, p := range passages {
		b.WriteString(fmt.Sprintf(
			"<passage chunk_id=\"%s\" doc_id=\"%s\" doc_name=\"%s\" dataset_id=\"%s\"%s>\n",
			xmlEscape(p.ChunkID), xmlEscape(p.DocID), xmlEscape(p.DocName), xmlEscape(p.DatasetID),
			refs[[2]string{p.DatasetID, p.ChunkID}].attribute))
		b.WriteString(fmt.Sprintf("<content>%s</content>\n", xmlEscape(p.Content)))
		b.WriteString("</passage>\n")
	}
	if len(passages) == 0 {
		b.WriteString("<note>The subgraph has no source passages in scope. Treat the nodes and edges above as a map of what the corpus connects, and read the documents the nodes name with grep_chunks / list_chunks before answering.</note>\n")
	}
	b.WriteString(graphEvidenceNote)
	b.WriteString("</kg_explore>")
	return b.String()
}

func renderGraphMatches(ctx context.Context, result KgExploreResult) string {
	var output strings.Builder
	fmt.Fprintf(&output, "<graph_result operation=%q>\n", xmlEscape(result.Operation))
	reg := evidenceRegistryFrom(ctx)
	refs := graphPassageReferences(reg, result.Passages)
	relationDetails := false
	for _, match := range result.Matches {
		names := match.Names
		if match.Page == 0 {
			names = names[:min(len(names), graphExploreMaxEntities)]
		}
		relations := match.Relations[:min(len(match.Relations), graphExploreMaxRelations)]
		fmt.Fprintf(&output, "<match dataset_id=%q template_id=%q status=%q complete=%q preview_truncated=%q",
			xmlEscape(match.DatasetID), xmlEscape(match.TemplateID), match.Status, fmt.Sprint(match.Complete),
			fmt.Sprint(len(names) < len(match.Names) || len(relations) < len(match.Relations) || len(match.Entities) > graphExploreMaxEntities))
		if match.Complete && match.NeighborCount != nil {
			fmt.Fprintf(&output, " neighbor_count=%q", fmt.Sprint(*match.NeighborCount))
		}
		if match.EntityType != "" {
			fmt.Fprintf(&output, " entity_type=%q", xmlEscape(match.EntityType))
		}
		if match.Page > 0 {
			fmt.Fprintf(&output, " page=%q", fmt.Sprint(match.Page))
			if match.NextPage > 0 {
				fmt.Fprintf(&output, " next_page=%q", fmt.Sprint(match.NextPage))
			}
		}
		if match.RelationPage > 0 {
			relationDetails = true
			fmt.Fprintf(&output, " relation_page=%q", fmt.Sprint(match.RelationPage))
		}
		if match.Page > 0 || match.RelationPage > 0 {
			fmt.Fprintf(&output, " relation_count=%q", fmt.Sprint(match.RelationCount))
			if match.NextRelationPage > 0 {
				fmt.Fprintf(&output, " next_relation_page=%q", fmt.Sprint(match.NextRelationPage))
			}
		}
		output.WriteString(">\n")
		for _, entity := range match.Entities[:min(len(match.Entities), graphExploreMaxEntities)] {
			fmt.Fprintf(&output, "<entity name=%q type=%q/>\n", xmlEscape(entity.Name), xmlEscape(entity.Type))
		}
		for _, name := range names {
			fmt.Fprintf(&output, "<%s name=%q/>\n", graphResultNameLabel(result.Operation, match.Status), xmlEscape(name))
		}
		for _, relation := range relations {
			fmt.Fprintf(&output, "<relation from=%q to=%q type=%q", xmlEscape(relation.From), xmlEscape(relation.To), xmlEscape(relation.Type))
			focus := relation.From
			if len(match.Entities) > 0 {
				focus = match.Entities[0].Name
			}
			ref := recordGraphEvidence(ctx, reg, refs, relation, GraphReference{
				DatasetID: match.DatasetID, TemplateID: match.TemplateID, Focus: focus,
			})
			output.WriteString(ref)
			if ref == "" && match.RelationPage > 0 {
				output.WriteString(` source_status="unavailable"`)
			}
			output.WriteString("/>\n")
		}
		output.WriteString("</match>\n")
	}
	for _, p := range result.Passages {
		content := p.Content
		if relationDetails {
			// Keep multi-page verification within its evidence budget. The
			// citation itself still opens the full original chunk.
			content = truncateRunes(content, 220)
		}
		fmt.Fprintf(&output, "<passage chunk_id=%q doc_id=%q doc_name=%q dataset_id=%q%s><content>%s</content></passage>\n",
			xmlEscape(p.ChunkID), xmlEscape(p.DocID), xmlEscape(p.DocName), xmlEscape(p.DatasetID), refs[[2]string{p.DatasetID, p.ChunkID}].attribute, xmlEscape(content))
	}
	output.WriteString(graphEvidenceNote)
	output.WriteString("</graph_result>")
	return output.String()
}

type graphPassageReference struct {
	attribute  string
	documentID string
}

func graphPassageReferences(reg *EvidenceRegistry, passages []KgPassage) map[[2]string]graphPassageReference {
	refs := make(map[[2]string]graphPassageReference, len(passages))
	for _, passage := range passages {
		refs[[2]string{passage.DatasetID, passage.ChunkID}] = graphPassageReference{
			attribute: refAttrOf(reg, passage.ChunkID), documentID: passage.DocID,
		}
	}
	return refs
}

func recordGraphEvidence(ctx context.Context, reg *EvidenceRegistry, refs map[[2]string]graphPassageReference, relation KgRelation, graph GraphReference) string {
	docScope, _ := resolveDocumentScope(ctx, nil)
	graph.From, graph.To, graph.Type = relation.From, relation.To, relation.Type
	var first string
	for _, id := range relation.SourceChunkIDs {
		ref := refs[[2]string{graph.DatasetID, id}]
		if ref.attribute == "" {
			continue
		}
		if first == "" {
			first = ref.attribute
		}
		if docScope != nil {
			graph.DocumentID = relation.DocID
			if graph.DocumentID == "" {
				graph.DocumentID = ref.documentID
			}
			if !slices.Contains(docScope, graph.DocumentID) {
				continue
			}
		}
		reg.recordGraphRelation(id, graph)
	}
	return first
}

const graphEvidenceNote = "<note>Return the actual graph result and preserve stored edge orientation. Generic edges only establish a link. Passage refs identify source excerpts; an excerpt supports an event or causal claim only if its text states it directly. Explaining an edge with citations does not request a narrative. For topology answers, format every edge line as endpoints, stored direction, specific edge type if any, and refs. Omit quotations and parenthetical background.</note>\n"

func graphResultNameLabel(operation, status string) string {
	if status == "ambiguous" {
		return "candidate"
	}
	if operation == "path" {
		return "path_node"
	}
	return "neighbor"
}
