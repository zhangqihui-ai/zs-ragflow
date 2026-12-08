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

// JSONParser handles JSON and JSON Lines files. In .jsonl and .ldjson files,
// each valid line becomes one item. Other inputs are parsed by shape, so a
// JSON array produces one item per element and an object produces one item.

package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"ragflow/internal/parser/charset"
)

// JSONParser handles JSON / JSONL / LDJSON files.
type JSONParser struct{}

func NewJSONParser() *JSONParser {
	return &JSONParser{}
}

func (p *JSONParser) String() string {
	return "JSONParser"
}

// ParseWithResult reads declared JSON Lines files one value per line and
// detects the shape of other JSON input. Each record becomes a text item.
func (p *JSONParser) ParseWithResult(ctx context.Context, filename string, data []byte) ParseResult {
	decoded, encName := charset.DecodeToUTF8(data, "application/json")
	text := string(bytes.TrimSpace(decoded))
	if text == "" {
		return ParseResult{
			File: map[string]any{
				"name":     filename,
				"size":     len(data),
				"encoding": encName,
			},
			JSON: []DocItem{NewTextJSONItem("")},
		}
	}

	var items []map[string]any
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jsonl", ".ldjson":
		// A line can hold any JSON value, including an array or scalar.
		items = parseJSONLines(text)
	}
	if items == nil {
		items = parseJSONContent(text)
	}
	if items == nil {
		items = []map[string]any{{"text": "", "doc_type_kwd": "text"}}
	}
	return ParseResult{
		File: map[string]any{
			"name":     filename,
			"size":     len(data),
			"encoding": encName,
		},
		JSON: MapsToItems(items),
	}
}

// parseJSONContent detects the JSON shape and dispatches.
func parseJSONContent(text string) []map[string]any {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}

	// 1. Try JSON array: [...]
	if strings.HasPrefix(trimmed, "[") {
		return parseJSONArray(trimmed)
	}

	// 2. Try single JSON object: {...}
	if strings.HasPrefix(trimmed, "{") {
		// Prefer parsing as a single JSON object first (matches
		// Python's json.loads(txt) whole-document test). Only fall
		// back to JSONL when that fails and the content still looks
		// line-delimited.
		if err := json.Unmarshal([]byte(trimmed), &map[string]any{}); err == nil {
			return parseSingleJSONObject(trimmed)
		}
		if isJSONL(trimmed) {
			return parseJSONLines(trimmed)
		}
		return []map[string]any{{"text": trimmed, "doc_type_kwd": "text"}}
	}

	// 3. Fallback: treat as text.
	return []map[string]any{{"text": trimmed, "doc_type_kwd": "text"}}
}

// isJSONL returns true when the content looks like newline-delimited
// JSON (multiple lines each starting with '{').
func isJSONL(text string) bool {
	objCount := 0
	for line := range strings.Lines(text) {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "{") {
			objCount++
			if objCount >= 2 {
				return true
			}
		}
	}
	return false
}

// parseJSONArray unmarshals a JSON array and emits one item per element.
func parseJSONArray(text string) []map[string]any {
	var arr []any
	if err := unmarshalJSON([]byte(text), &arr); err != nil {
		// Fallback: emit as plain text.
		return []map[string]any{{"text": text, "doc_type_kwd": "text"}}
	}
	if len(arr) == 0 {
		return nil
	}
	items := make([]map[string]any, 0, len(arr))
	for _, elem := range arr {
		if s, ok := elem.(string); ok {
			items = append(items, map[string]any{
				"text":         s,
				"doc_type_kwd": "text",
			})
		} else {
			// Re-marshal non-string elements.
			b, err := marshalJSON(elem)
			if err != nil {
				items = append(items, map[string]any{
					"text":         fmt.Sprintf("%v", elem),
					"doc_type_kwd": "text",
				})
			} else {
				items = append(items, map[string]any{
					"text":         string(b),
					"doc_type_kwd": "text",
				})
			}
		}
	}
	return items
}

// parseSingleJSONObject unmarshals a single JSON object and emits one item.
func parseSingleJSONObject(text string) []map[string]any {
	var obj map[string]any
	if err := unmarshalJSON([]byte(text), &obj); err != nil {
		return []map[string]any{{"text": text, "doc_type_kwd": "text"}}
	}
	b, err := marshalJSON(obj)
	if err != nil {
		return []map[string]any{{"text": fmt.Sprintf("%v", obj), "doc_type_kwd": "text"}}
	}
	return []map[string]any{{"text": string(b), "doc_type_kwd": "text"}}
}

// parseJSONLines parses line-delimited JSON. Each non-empty line is
// independently unmarshalled; lines that fail to parse are skipped.
func parseJSONLines(text string) []map[string]any {
	var items []map[string]any
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Each line should be a JSON object.
		var obj map[string]any
		if err := unmarshalJSON([]byte(line), &obj); err != nil {
			// Also try as a string or other standalone value.
			var val any
			if err2 := unmarshalJSON([]byte(line), &val); err2 != nil {
				// Unparseable line — skip, matching Python behaviour.
				continue
			} else {
				if s, ok := val.(string); ok {
					items = append(items, map[string]any{
						"text":         s,
						"doc_type_kwd": "text",
					})
				} else {
					b, _ := marshalJSON(val)
					items = append(items, map[string]any{
						"text":         string(b),
						"doc_type_kwd": "text",
					})
				}
			}
			continue
		}
		b, err := marshalJSON(obj)
		if err != nil {
			continue
		}
		items = append(items, map[string]any{
			"text":         string(b),
			"doc_type_kwd": "text",
		})
	}
	return items
}

// unmarshalJSON is json.Unmarshal with each number kept as written, as a
// json.Number. Decoded into a float64, an id above 2^53 changed digits
// (12345678901234567890 became 12345678901234567000) and 1.50 became 1.5.
// Data after the value is an error, as it is for json.Unmarshal.
func unmarshalJSON(data []byte, v any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(v); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("json: data after the top-level value")
	}
	return nil
}

// marshalJSON is json.Marshal without HTML escaping. json.Marshal writes
// <, > and & as \u003c, \u003e and \u0026, which is meant for embedding in
// HTML and garbles the text a chunk is searched and read as.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
