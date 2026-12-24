package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"

	"ragflow/internal/ingestion/component/schema"
)

var builtinCompilers = []struct{ kind, title, product string }{
	{"knowledge_graph", "Graph（知识图谱）", "实体和关系图谱"},
	{"mind_map", "Mindmap（思维导图）", "思维导图"},
	{"page_index", "PageIndex（页面索引）", "文档页面索引"},
	{"timeline", "Timeline（时间线）", "事件时间线"},
	{"tree", "Tree（目录树）", "分层目录树"},
	{"wiki", "Wiki（百科）", "百科词条和链接"},
}

// BuiltinCompilerKind recognizes only the reserved groups shipped with the application.
func BuiltinCompilerKind(groupID string) string {
	if kind, ok := strings.CutPrefix(groupID, "builtin:"); ok {
		for _, item := range builtinCompilers {
			if item.kind == kind {
				return kind
			}
		}
	}
	return ""
}

func (r *Registry) addCompilerPipelines() error {
	general, ok := r.Get("general")
	if !ok {
		return fmt.Errorf("missing general pipeline")
	}
	raw, err := json.Marshal(general.DSL)
	if err != nil {
		return err
	}
	for _, item := range builtinCompilers {
		tpl := &BuiltinPipeline{BuiltinPipelineMeta: BuiltinPipelineMeta{
			ParserID: "compile_" + item.kind, Title: item.title, Filename: general.Filename,
			Description: "使用通用解析模板和系统默认模型，生成" + item.product + "。",
		}}
		if err := json.Unmarshal(raw, &tpl.DSL); err != nil {
			return err
		}
		if err := insertCompiler(tpl.DSL, item.kind); err != nil {
			return err
		}
		r.templates[tpl.ParserID] = tpl
		r.list = append(r.list, &tpl.BuiltinPipelineMeta)
	}
	return nil
}

// Keep the executable DAG and the read-only canvas in sync.
func insertCompiler(dsl map[string]any, kind string) error {
	const id = "Compiler:Builtin"
	components, _ := dsl["components"].(map[string]any)
	var extractor, tokenizer string
	for key := range components {
		if strings.HasPrefix(key, "Extractor:") {
			extractor = key
		}
		if strings.HasPrefix(key, "Tokenizer:") {
			tokenizer = key
		}
	}
	graph, _ := dsl["graph"].(map[string]any)
	nodes, _ := graph["nodes"].([]any)
	edges, _ := graph["edges"].([]any)
	var position map[string]any
	for _, raw := range nodes {
		node, _ := raw.(map[string]any)
		if node["id"] == tokenizer {
			position, _ = node["position"].(map[string]any)
			if x, ok := position["x"].(float64); ok {
				node["position"] = map[string]any{"x": x + 300, "y": position["y"]}
			}
		}
	}
	for _, raw := range edges {
		edge, _ := raw.(map[string]any)
		if position == nil || edge["source"] != extractor || edge["target"] != tokenizer {
			continue
		}
		params := map[string]any{
			"compilation_template_group_id": "builtin:" + kind,
			"llm_id":                        schema.DefaultModel,
			"outputs":                       map[string]any{"chunks": map[string]any{"type": "Array<Object>", "value": []any{}}},
		}
		components[extractor].(map[string]any)["downstream"] = []any{id}
		components[tokenizer].(map[string]any)["upstream"] = []any{id}
		components[id] = map[string]any{
			"upstream": []any{extractor}, "downstream": []any{tokenizer},
			"obj": map[string]any{"component_name": "Compiler", "params": params},
		}
		graph["nodes"] = append(nodes, map[string]any{
			"id": id, "type": "compilationNode", "position": position,
			"sourcePosition": "right", "targetPosition": "left",
			"data": map[string]any{"name": "Compiler", "label": "Compiler", "form": params},
		})
		edge["target"] = id
		edge["id"] = "xy-edge__" + extractor + "start-" + id + "end"
		graph["edges"] = append(edges, map[string]any{"id": "xy-edge__" + id + "start-" + tokenizer + "end", "source": id, "sourceHandle": "start", "target": tokenizer, "targetHandle": "end"})
		return nil
	}
	return fmt.Errorf("general pipeline missing extractor to tokenizer connection")
}
