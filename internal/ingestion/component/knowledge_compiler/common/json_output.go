package common

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
)

// JSONOutput defines a compiler stage's structured response.
type JSONOutput struct {
	Name        string
	Schema      map[string]any
	AcceptArray bool
	Normalize   func(map[string]any) map[string]any
	validator   *jsonschema.Resolved
}

// NewJSONOutput prepares the response schema and a local validator.
func NewJSONOutput(name string, schema map[string]any) (*JSONOutput, error) {
	payload, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var parsed jsonschema.Schema
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return nil, err
	}
	// Strict providers require nullable fields to be present. Older prompt-only
	// models may omit those fields entirely.
	allowOmittedNullableFields(&parsed)
	validator, err := parsed.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("resolve %s output schema: %w", name, err)
	}
	return &JSONOutput{Name: name, Schema: schema, validator: validator}, nil
}

func allowOmittedNullableFields(schema *jsonschema.Schema) {
	if schema == nil {
		return
	}
	schema.Required = slices.DeleteFunc(schema.Required, func(name string) bool {
		field := schema.Properties[name]
		return field != nil && slices.Contains(field.Types, "null")
	})
	for _, field := range schema.Properties {
		allowOmittedNullableFields(field)
	}
	allowOmittedNullableFields(schema.Items)
}

// ObjectSchema builds a closed object schema accepted by strict-output providers.
func ObjectSchema(fields map[string]any) map[string]any {
	required := make([]string, 0, len(fields))
	for name := range fields {
		required = append(required, name)
	}
	slices.Sort(required)
	return map[string]any{
		"type": "object", "properties": fields, "required": required, "additionalProperties": false,
	}
}

// ArraySchema describes an array whose entries have the same schema.
func ArraySchema(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}
