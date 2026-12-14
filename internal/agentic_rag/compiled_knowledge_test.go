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
	"errors"
	"slices"
	"strings"
	"testing"

	"ragflow/internal/engine"
	enginetypes "ragflow/internal/engine/types"
)

type compiledProbeEngine struct {
	engine.DocEngine
	rows     []map[string]string
	err      error
	requests int
}

func (e *compiledProbeEngine) Search(_ context.Context, req *enginetypes.SearchRequest) (*enginetypes.SearchResult, error) {
	e.requests++
	if e.err != nil {
		return nil, e.err
	}
	for _, row := range e.rows {
		if !slices.Contains(req.KbIDs, row["kb_id"]) || !req.IncludeUnavailable {
			continue
		}
		matches := true
		for field, value := range req.Filter {
			if field == "knowledge_graph_kwd" {
				field = "type_kwd"
			}
			switch v := value.(type) {
			case string:
				matches = matches && row[field] == v
			case []string:
				matches = matches && slices.Contains(v, row[field])
			case map[string]any:
				for key, excluded := range v {
					matches = matches && row[key] != excluded
				}
			}
		}
		if matches {
			return &enginetypes.SearchResult{Chunks: []map[string]any{{"id": "product"}}}, nil
		}
	}
	return &enginetypes.SearchResult{}, nil
}

func TestCompiledToolSelection(t *testing.T) {
	const base = grepChunksToolName
	const structure = navigateStructureToolName
	const tree = navigateTreeToolName
	const graph = graphExploreToolName
	const outline = graphDocOutlineToolName
	catalogRows := []map[string]string{
		{"kb_id": "kb", "doc_id": "catalog", "compile_kwd": "timeline", "type_kwd": "entity"},
	}
	mixedRows := append(slices.Clone(catalogRows),
		map[string]string{"kb_id": "kb", "doc_id": "map", "compile_kwd": "mind_map", "type_kwd": "entity"},
		map[string]string{"kb_id": "kb", "doc_id": "graph", "compile_kwd": "graph", "type_kwd": "entity"},
		map[string]string{"kb_id": "kb", "doc_id": "tree", "compile_kwd": "page_index", "type_kwd": "nav_doc"},
	)
	for _, tc := range []struct {
		name    string
		rows    []map[string]string
		docs    []string
		err     error
		want    []string
		hasHint []string
		noHint  []string
	}{
		{name: "ordinary", want: []string{base}, noHint: []string{structure, tree, graph, outline}},
		{name: "wiki and build marker", rows: []map[string]string{
			{"kb_id": "kb", "compile_kwd": "wiki", "type_kwd": "wiki_page"},
			{"kb_id": "kb", "compile_kwd": "graph", "type_kwd": "kg_build_meta"},
			{"kb_id": "outside", "compile_kwd": "graph", "type_kwd": "entity"},
			{"kb_id": "kb", "compile_kwd": "tree", "type_kwd": "entity", "scope_kwd": "dataset"},
		}, want: []string{base}},
		{name: "timeline", rows: catalogRows, want: []string{base, structure}, hasHint: []string{"catalog"}, noHint: []string{"mindmap", tree, graph}},
		{name: "mixed", rows: mixedRows, want: []string{base, tree, structure, graph, outline}, hasHint: []string{"catalog", "mindmap", tree, graph, outline}},
		{name: "only graph within scope", rows: mixedRows, docs: []string{"graph"}, want: []string{base, graph, outline}, hasHint: []string{graph, outline}, noHint: []string{structure, tree}},
		{name: "only mind map within scope", rows: mixedRows, docs: []string{"map"}, want: []string{base, structure}, hasHint: []string{"mindmap"}, noHint: []string{"catalog", graph}},
		{name: "only nav leaf within scope", rows: mixedRows, docs: []string{"tree"}, want: []string{base, tree}, hasHint: []string{tree}, noHint: []string{structure, graph}},
		{name: "empty scope", rows: mixedRows, docs: []string{}, want: []string{base}},
		{name: "engine failure", rows: mixedRows, err: errors.New("index unavailable"), want: []string{base}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			de := &compiledProbeEngine{rows: tc.rows, err: tc.err}
			ctx := withDocumentScope(t.Context(), tc.docs)
			// Even a base template listing a compiled tool must not duplicate
			// it or expose it when its product is absent.
			tmpl := Template{Tools: []string{base, graph}}
			tools, capabilities := toolsForRun(ctx, tmpl, Input{TenantID: "tenant", DatasetIDs: []string{"kb"}}, de)
			var names []string
			for _, tool := range tools {
				info, err := tool.Info(ctx)
				if err != nil {
					t.Fatal(err)
				}
				names = append(names, info.Name)
			}
			if !slices.Equal(names, tc.want) {
				t.Fatalf("tools = %v, want %v", names, tc.want)
			}
			const basePrompt = "custom prompt"
			prompt := compiledToolInstruction(basePrompt, names, capabilities)
			if !strings.HasPrefix(prompt, basePrompt) || len(names) == 1 && prompt != basePrompt {
				t.Fatalf("unexpected prompt: %q", prompt)
			}
			for _, hint := range tc.hasHint {
				if !strings.Contains(prompt, hint) {
					t.Errorf("missing %q in %q", hint, prompt)
				}
			}
			for _, hint := range tc.noHint {
				if strings.Contains(prompt, hint) {
					t.Errorf("unexpected %q in %q", hint, prompt)
				}
			}
			if tc.docs != nil && len(tc.docs) == 0 && de.requests != 0 {
				t.Errorf("empty scope sent %d searches", de.requests)
			}
		})
	}
}

func TestParseTypedMindMapStructure(t *testing.T) {
	rows := []structureRow{
		{TemplateKind: "mind_map", KnowledgeGraphKwd: "entity", Content: `{"name":"main topic"}`},
		{TemplateKind: "mind_map", KnowledgeGraphKwd: "relation", Content: `{"from":"main topic","to":"branch"}`},
		{TemplateKind: "page_index", KnowledgeGraphKwd: "entity", Content: `{"name":"chapter"}`},
	}
	nodes, edges := parseCompiledStructure(rows, kindListOf(structureKindsFor("mindmap")))
	if len(nodes) != 1 || nodes[0]["name"] != "main topic" || len(edges) != 1 {
		t.Fatalf("expected one mind map node and edge, got %v and %v", nodes, edges)
	}
	nodes, edges = parseCompiledStructure(rows, kindListOf(structureKindsFor("catalog")))
	if len(nodes) != 1 || nodes[0]["name"] != "chapter" || len(edges) != 0 {
		t.Fatalf("expected one catalog node, got %v and %v", nodes, edges)
	}
}

func TestDescribeAvailableToolsByDataset(t *testing.T) {
	de := &compiledProbeEngine{rows: []map[string]string{
		{"kb_id": "graph", "doc_id": "doc", "compile_kwd": "graph", "type_kwd": "entity"},
	}}
	for _, tc := range []struct {
		name       string
		datasetIDs []string
		tmpl       Template
		want       map[string]bool
	}{
		{
			name:       "ordinary dataset",
			datasetIDs: []string{"ordinary"},
			tmpl:       Template{Tools: []string{grepChunksToolName}},
			want:       map[string]bool{grepChunksToolName: false},
		},
		{
			name:       "graph dataset",
			datasetIDs: []string{"ordinary", "graph"},
			tmpl:       Template{Tools: []string{grepChunksToolName}},
			want:       map[string]bool{graphExploreToolName: true, graphDocOutlineToolName: true, grepChunksToolName: false},
		},
		{
			name:       "explicit tools",
			datasetIDs: []string{"graph"},
			tmpl:       Template{Tools: []string{grepChunksToolName, graphExploreToolName, navigateStructureToolName}, strictTools: true},
			want:       map[string]bool{graphExploreToolName: true, grepChunksToolName: false},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools, err := describeAvailableTools(t.Context(), tc.tmpl, tc.datasetIDs, de)
			if err != nil {
				t.Fatal(err)
			}
			if len(tools) != len(tc.want) {
				t.Fatalf("tools = %v, want %v", tools, tc.want)
			}
			for _, tool := range tools {
				wantCompiled, ok := tc.want[tool.Name]
				if !ok || wantCompiled != tool.CompiledArtifact || tool.Description == "" {
					t.Errorf("unexpected tool description: %+v", tool)
				}
			}
		})
	}
}

func TestGraphAnswerEvidenceRules(t *testing.T) {
	for _, name := range []string{graphExploreToolName, graphDocOutlineToolName} {
		prompt := compiledToolInstruction("base", []string{name}, compiledCapabilities{})
		if !strings.Contains(prompt, graphAnswerInstruction) {
			t.Errorf("graph evidence rule is missing for %s", name)
		}
	}
	if prompt := compiledToolInstruction("base", []string{"grep_chunks"}, compiledCapabilities{}); prompt != "base" {
		t.Error("ordinary retrieval received graph-specific instructions")
	}
	for _, evidence := range []string{"<graph_result operation=\"path\">", "<kg_explore query=\"a\">", "<kg_doc_outline docs=\"1\">"} {
		if !strings.Contains(finalizeInstructionFor(evidence), graphAnswerInstruction) {
			t.Errorf("fallback synthesis lost the graph evidence rule for %s", evidence)
		}
	}
	if finalizeInstructionFor("<passage>text only</passage>") != finalizeInstruction {
		t.Error("ordinary fallback synthesis received graph-specific instructions")
	}
}

func TestGraphReviewRetainsAuthoritativeEdgesAndSourceRefs(t *testing.T) {
	evidence := "<graph_result operation=\"path\">\n<relation from=\"Bravo\" to=\"Alpha\" ref=\"2\"/>"
	draft := "Alpha caused Bravo to close [ID:2]."
	messages := graphReviewMessages("How are Alpha and Bravo connected?", draft, evidence)
	if !strings.Contains(messages[0].Content, graphAnswerInstruction) {
		t.Fatal("review must apply the graph evidence rule")
	}
	if !strings.Contains(messages[1].Content, evidence) || !strings.Contains(messages[1].Content, draft) {
		t.Fatal("review must see the authoritative edges, refs and proposed answer")
	}
}
