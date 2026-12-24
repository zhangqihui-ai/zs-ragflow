package pipeline

import (
	"strings"
	"testing"

	"ragflow/internal/ingestion/component/schema"
)

func TestBuiltinCompilerPipelines(t *testing.T) {
	r, err := DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	general, _ := r.Get("general")
	if len(general.DSL["components"].(map[string]any)) != 5 {
		t.Fatal("general template was modified")
	}
	count := 0
	for _, item := range r.List().BuiltinPipelines {
		kind, ok := strings.CutPrefix(item.ParserID, "compile_")
		if !ok {
			continue
		}
		count++
		tpl, ok := r.Get(item.ParserID)
		if !ok || !r.IsValid(item.ParserID) {
			t.Fatal(item.ParserID)
		}
		components := tpl.DSL["components"].(map[string]any)
		graph := tpl.DSL["graph"].(map[string]any)
		if len(components) != 6 || len(graph["nodes"].([]any)) != 6 || len(graph["edges"].([]any)) != 5 {
			t.Fatal(item.ParserID)
		}
		for _, raw := range graph["edges"].([]any) {
			e := raw.(map[string]any)
			src, dst := e["source"].(string), e["target"].(string)
			if components[src].(map[string]any)["downstream"].([]any)[0] != dst || components[dst].(map[string]any)["upstream"].([]any)[0] != src {
				t.Fatalf("invalid edge %v", e)
			}
		}
		dsl, err := LoadBuiltinDSL(item.ParserID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := NewPipelineFromDSL([]byte(dsl), "test"); err != nil {
			t.Fatal(err)
		}
		cfg, err := BuildParserConfig([]byte(dsl), nil)
		if err != nil {
			t.Fatal(err)
		}
		params, _ := cfg["Compiler:Builtin"].(map[string]any)
		group, _ := params["compilation_template_group_id"].(string)
		if BuiltinCompilerKind(group) != kind || params["llm_id"] != schema.DefaultModel {
			t.Fatalf("%s: %v", kind, params)
		}
	}
	if count != 6 {
		t.Fatalf("got %d compiler pipelines", count)
	}
}
