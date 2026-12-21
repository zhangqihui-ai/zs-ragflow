// Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package document

import (
	"ragflow/internal/entity"
	"testing"
)

func TestExtractionEvidence(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{{Index: 32, Page: 3, Markdown: "本次收入 200 元", Positions: [][]int{{3, 1, 2, 3, 4}}}}
	req := ExtractionRequest{Mode: "fields", Evidence: true, Fields: []ExtractionField{{Name: "收入", Type: "number"}, {Name: "空", Type: "string", Required: true}}}
	answer := `{"fields":[{"name":"收入","value":200,"block":1,"quote":"收入 200 元","explanation":"ignored","source":{"page":15}},{"name":"extra","value":42}]}`
	result, err := decodeExtraction("```json\n"+answer+"\n```", req, blocks)
	if err != nil || len(result.Fields) != 2 || result.Fields[1].Value != nil {
		t.Fatalf("unexpected result %#v %v", result, err)
	}
	v := result.Fields[0]
	if v.Explanation != "" || v.Source == nil || v.Source.Page != 3 || v.Source.Index != 32 || v.Source.Markdown != v.Quote || v.Value != float64(200) || blocks[0].Markdown != "本次收入 200 元" {
		t.Fatalf("invalid evidence %#v", v)
	}
	req.Evidence = false
	result, err = decodeExtraction(answer, req, blocks)
	if err != nil || result.Fields[0].Source != nil || result.Fields[0].Quote != "" {
		t.Fatal("evidence leaked")
	}
}

func TestExtractionUntrustedResponse(t *testing.T) {
	req := ExtractionRequest{Mode: "prompt", Evidence: true}
	for _, answer := range []string{`{"fields":[{"name":"x","value":true,"quote":"missing","block":1,"source":{"page":33}}]}`, `{"fields":[{"name":"x","value":true,"quote":"text","block":40}]}`} {
		result, err := decodeExtraction(answer, req, []entity.ParsedMarkdownBlock{{Markdown: "text"}})
		if err != nil || result.Fields[0].Source != nil || result.Fields[0].Block != 0 {
			t.Fatal("accepted invalid citation")
		}
	}
	for _, answer := range []string{"invalid", `{"fields":[]}`, `{"fields":[{"name":"x"},{"name":"x"}]}`} {
		if _, err := decodeExtraction(answer, req, nil); err == nil {
			t.Fatal("unexpected success")
		}
	}
}

func TestExtractionSchema(t *testing.T) {
	field := ExtractionField{Name: "items", Type: "array", Children: []ExtractionField{{Name: "flag", Type: "boolean"}}}
	if !validFields([]ExtractionField{field}, false) || validFields([]ExtractionField{field, field}, false) || validFields([]ExtractionField{field}, true) {
		t.Fatal("invalid schema validation")
	}
	rows := typedValue(field, []any{map[string]any{"flag": false, "extra": true}}).([]any)
	obj := rows[0].(map[string]any)
	if len(obj) != 1 || obj["flag"] != false || typedValue(field.Children[0], "false") != nil {
		t.Fatal("invalid type coercion")
	}
}
