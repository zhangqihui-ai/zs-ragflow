package structure

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"

	"ragflow/internal/ingestion/component/knowledge_compiler/common"
)

func graphOutputs(config map[string]any, lang string, hasRelations bool) (entities, relations *common.JSONOutput, err error) {
	entityConfig, relationConfig, typed := hypergraphFieldConfigs(config)
	entities, err = graphOutput("graph_entities", entityConfig, lang, typed, false)
	if err != nil || !hasRelations {
		return entities, nil, err
	}
	relations, err = graphOutput("graph_relations", relationConfig, lang, typed, true)
	return entities, relations, err
}

func graphOutput(name string, config map[string]any, lang string, typed, relation bool) (*common.JSONOutput, error) {
	stringSchema := map[string]any{"type": "string"}
	fields := map[string]any{}
	extras := configFields(config)
	if typed {
		fields["type"] = stringSchema
		fields["description"] = stringSchema
		fields["source_chunk_ids"] = common.ArraySchema(stringSchema)
		if relation {
			fields["source"], fields["target"] = stringSchema, stringSchema
		} else {
			fields["name"] = stringSchema
		}
		extras = configOutputFields(config)
	}
	for _, raw := range extras {
		field, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		key := strings.TrimSpace(firstStringOf(field["name"]))
		if key == "" {
			continue
		}
		var schema map[string]any
		if shape := common.Localize(field["shape"], lang); shape != "" {
			var example any
			decoder := json.NewDecoder(bytes.NewBufferString(shape))
			decoder.UseNumber()
			if !json.Valid([]byte(shape)) || decoder.Decode(&example) != nil {
				// A free-form prompt example need not be JSON. Keep this stage
				// on object mode rather than guessing the field's structure.
				return nil, nil
			}
			schema = exampleSchema(example)
			if schema == nil {
				return nil, nil
			}
		} else {
			switch firstStringOf(field["type"]) {
			case "list":
				schema = common.ArraySchema(stringSchema)
			case "int":
				schema = map[string]any{"type": "integer"}
			case "float":
				schema = map[string]any{"type": "number"}
			case "bool":
				schema = map[string]any{"type": "boolean"}
			case "", "str":
				schema = maps.Clone(stringSchema)
			default:
				return nil, nil
			}
		}
		if required, ok := field["required"].(bool); ok && !required {
			schema["type"] = []string{schema["type"].(string), "null"}
		}
		fields[key] = schema
	}
	if len(fields) == 0 {
		return nil, nil
	}
	output, err := common.NewJSONOutput(name, common.ObjectSchema(map[string]any{"items": common.ArraySchema(common.ObjectSchema(fields))}))
	if err != nil {
		return nil, err
	}
	output.AcceptArray = true
	output.Normalize = func(raw map[string]any) map[string]any {
		fallback := entityItemFallbackKeys
		if relation {
			fallback = relationItemFallbackKeys
		}
		items := unwrapItems(raw, fallback...)
		if items == nil {
			return raw
		}
		for _, item := range items {
			for canonical, aliases := range map[string][]string{
				"name":   {"name", "entity", "entity_name", "label", "title"},
				"source": sourceEndpointAliases, "target": targetEndpointAliases, "type": relationTypeAliases,
			} {
				if _, expected := fields[canonical]; !expected {
					continue
				}
				if value, exists := item[canonical]; exists && value != "" {
					continue
				}
				for _, alias := range aliases {
					if value, exists := item[alias]; exists && value != "" {
						item[canonical] = value
						if _, expected := fields[alias]; !expected {
							delete(item, alias)
						}
						break
					}
				}
			}
		}
		wire := make([]any, len(items))
		for i := range items {
			wire[i] = items[i]
		}
		return map[string]any{"items": wire}
	}
	return output, nil
}

func exampleSchema(example any) map[string]any {
	switch value := example.(type) {
	case string:
		return map[string]any{"type": "string"}
	case bool:
		return map[string]any{"type": "boolean"}
	case json.Number:
		kind := "number"
		if _, err := value.Int64(); err == nil {
			kind = "integer"
		}
		return map[string]any{"type": kind}
	case map[string]any:
		fields := make(map[string]any, len(value))
		for key, field := range value {
			schema := exampleSchema(field)
			if schema == nil {
				return nil
			}
			fields[key] = schema
		}
		return common.ObjectSchema(fields)
	case []any:
		if len(value) == 1 {
			if items := exampleSchema(value[0]); items != nil {
				return common.ArraySchema(items)
			}
		}
	}
	return nil
}
