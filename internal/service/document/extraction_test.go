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
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 32, Page: 3, Type: "text", Markdown: "本次收入 200 元", Positions: [][]int{{3, 1, 2, 3, 4}}},
		{Index: 33, Page: 0, Type: "table", Markdown: "| 服务/端口: | 32000-32010 |\n| --- | --- |\n| 协议: | TCP |"},
		{Index: 34, Page: 0, Type: "table", Markdown: "<table><tr><td>甲方</td><td>彩虹教育</td></tr></table>"},
	}
	req := ExtractionRequest{
		Mode:     "fields",
		Evidence: true,
		Fields: []ExtractionField{
			{Name: "收入", Type: "number"},
			{Name: "端口", Type: "string"},
			{Name: "甲方", Type: "string"},
			{Name: "空", Type: "string", Required: true},
		},
	}
	answer := `{"fields":[` +
		`{"name":"收入","value":"200","block":1,"quote":"收入 200 元","explanation":"ignored","source":{"page":15}},` +
		`{"name":"端口","value":"32000-32010","block":2,"quote":"服务/端口: 32000-32010"},` +
		`{"name":"甲方","value":"彩虹教育","block":3,"quote":"甲方 彩虹教育"},` +
		`{"name":"extra","value":42}]}`
	result, err := decodeExtraction("```json\n"+answer+"\n```", req, blocks)
	if err != nil || len(result.Fields) != 4 || result.Fields[3].Value != nil {
		t.Fatalf("unexpected result %#v %v", result, err)
	}
	v := result.Fields[0]
	if v.Explanation != "" || v.Source == nil || v.Source.Page != 3 || v.Source.Index != 32 || v.Quote != "收入 200 元" || v.Source.Markdown != "本次收入 200 元" || v.Value != float64(200) {
		t.Fatalf("invalid evidence %#v", v)
	}
	// Table blocks must match normalized quotes (omitted pipes / HTML tags) and
	// preserve the full original table Markdown so DOCX/Excel table locating works.
	port := result.Fields[1]
	if port.Source == nil || port.Source.Markdown != blocks[1].Markdown || port.Quote != "服务/端口: 32000-32010" {
		t.Fatalf("GFM table quote match failed or overwrote table markdown: %#v", port)
	}
	party := result.Fields[2]
	if party.Source == nil || party.Source.Markdown != blocks[2].Markdown || party.Quote != "甲方 彩虹教育" {
		t.Fatalf("HTML table quote match failed or overwrote table markdown: %#v", party)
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
	for _, answer := range []string{"invalid", `{"fields":[{"name":"x"},{"name":"x"}]}`} {
		if _, err := decodeExtraction(answer, req, nil); err == nil {
			t.Fatal("unexpected success")
		}
	}
	// Empty fields array is valid (document has no matching items).
	emptyRes, err := decodeExtraction(`{"fields":[]}`, req, nil)
	if err != nil || len(emptyRes.Fields) != 0 {
		t.Fatalf("expected valid empty fields, got %#v %v", emptyRes, err)
	}
	// Prompt mode accepts a plain flat JSON object fallback.
	flatRes, err := decodeExtraction(`Here is the result: {"甲方":"彩虹教育","金额":185000}`, req, nil)
	if err != nil || len(flatRes.Fields) != 2 || flatRes.Fields[0].Name != "甲方" || flatRes.Fields[1].Value != float64(185000) {
		t.Fatalf("expected prompt flat JSON fallback, got %#v %v", flatRes, err)
	}
}

func TestExtractionSchema(t *testing.T) {
	field := ExtractionField{Name: "items", Type: "array", Children: []ExtractionField{{Name: "flag", Type: "boolean"}}}
	if !validFields([]ExtractionField{field}, false) || validFields([]ExtractionField{field, field}, false) || validFields([]ExtractionField{field}, true) {
		t.Fatal("invalid schema validation")
	}
	rows := typedValue(field, []any{map[string]any{"flag": "false", "extra": true}}).([]any)
	obj := rows[0].(map[string]any)
	if len(obj) != 1 || obj["flag"] != false {
		t.Fatalf("expected string boolean coercion, got %#v", obj)
	}
	if typedValue(field.Children[0], "not-a-bool") != nil {
		t.Fatal("invalid boolean string accepted")
	}
	numField := ExtractionField{Name: "amount", Type: "number"}
	if got := typedValue(numField, "185,000.50"); got != float64(185000.5) {
		t.Fatalf("expected comma-formatted number string coercion, got %#v", got)
	}
	dateField := ExtractionField{Name: "year", Type: "date"}
	if got := typedValue(dateField, float64(2026)); got != "2026" {
		t.Fatalf("expected numeric date coercion to string, got %#v", got)
	}
}
