package wiki

import "ragflow/internal/ingestion/component/knowledge_compiler/common"

func wikiMapOutput() (*common.JSONOutput, error) {
	text := map[string]any{"type": "string"}
	entry := func(fields map[string]any) map[string]any {
		fields["source_chunk_id"] = text
		return common.ArraySchema(common.ObjectSchema(fields))
	}
	return common.NewJSONOutput("wiki_map", common.ObjectSchema(map[string]any{
		"entities": entry(map[string]any{
			"name": text, "type": text, "aliases": common.ArraySchema(text),
		}),
		"concepts": entry(map[string]any{"term": text, "definition_excerpt": text}),
		"claims": entry(map[string]any{
			"statement": text, "subject": text, "confidence": map[string]any{"type": "string", "enum": []string{"explicit"}},
		}),
		"relations": entry(map[string]any{"from": text, "to": text, "type": text}),
		"topics":    entry(map[string]any{"path": text, "description": text}),
	}))
}
