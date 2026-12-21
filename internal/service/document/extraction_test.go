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
	"encoding/json"
	"ragflow/internal/entity"
	"reflect"
	"strings"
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

func TestExtractionArrayItems(t *testing.T) {
	for _, tc := range []struct {
		kind, input, want string
	}{
		{"string", `["A",12,true]`, `["A","12","true"]`},
		{"date", `["2026-01-01"]`, `["2026-01-01"]`},
		{"number", `["1,000.5",0,-2]`, `[1000.5,0,-2]`},
		{"integer", `["1,000",0,-2]`, `[1000,0,-2]`},
		{"boolean", `["false",true]`, `[false,true]`},
		{"object", `[{"count":"2"}]`, `[{"count":2}]`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := ExtractionField{Name: "items", Type: "array", ItemType: tc.kind}
			if tc.kind == "object" {
				f.Children = []ExtractionField{{Name: "count", Type: "integer"}}
			}
			req := ExtractionRequest{Mode: "fields", Fields: []ExtractionField{f}}
			raw, err := req.snapshot()
			var saved ExtractionRequest
			if err != nil || json.Unmarshal(raw, &saved) != nil || !reflect.DeepEqual(saved, req) {
				t.Fatalf("config round trip: %s, %v", raw, err)
			}
			got, err := decodeExtraction(`{"fields":[{"name":"items","value":`+tc.input+`}]}`, saved, nil)
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(got.Fields[0].Value)
			if err != nil || string(b) != tc.want {
				t.Fatalf("got %s, want %s", b, tc.want)
			}
		})
	}
}

func TestExtractionInvalidArrayItems(t *testing.T) {
	for _, f := range []ExtractionField{
		{Name: "x", Type: "array", ItemType: "array"},
		{Name: "x", Type: "array", ItemType: "unknown"},
		{Name: "x", Type: "array", ItemType: "object"},
		{Name: "x", Type: "array", ItemType: "number", Children: []ExtractionField{{Name: "sub", Type: "string"}}},
		{Name: "x", Type: "integer", ItemType: "number"},
	} {
		if validFields([]ExtractionField{f}, false) {
			t.Fatalf("accepted %#v", f)
		}
	}
	if typedValue(ExtractionField{Type: "array", ItemType: "integer"}, []any{1.5, "2.3", "9007199254740993"}) != nil {
		t.Fatal("accepted invalid integers")
	}
}

func TestExtractionCrossBlockAndFallbackEvidence(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 57, Markdown: "预期在六个月内完成正数开发测试环境升级相关工作，可以满足公司一年内的开发测试资源需求和平台服务需求。"},
		{Index: 59, Markdown: "## 决策"},
		{Index: 60, Markdown: "为完善公司开发测试环境基础设施，建议会议同意："},
		{Index: 61, Markdown: "一是实施开发测试环境服务架构升级，将互联网业务区迁移至港区机房，并新增AI算力部署区域；"},
		{Index: 62, Markdown: "二是完全采购自建算力池的方式，采购4台国产AI算力服务器及配套设备，预计投资670万元；"},
		{Index: 63, Markdown: "三是采取统一采购公有云模型Token服务，采用移动 Token Plan 组合方案，预计费用每年25.2万元。"},
	}
	req := ExtractionRequest{
		Mode:     "fields",
		Evidence: true,
		Fields: []ExtractionField{
			{Name: "跨块拼接", Type: "string"},
			{Name: "标题偏移", Type: "string"},
			{Name: "省略号拼接", Type: "string"},
			{Name: "省略引文", Type: "string"},
			{Name: "幻觉引文", Type: "string"},
		},
	}
	answer := `{"fields":[` +
		`{"name":"跨块拼接","value":"升级与采购","block":4,"quote":"一是实施开发测试环境服务架构升级，将互联网业务区迁移至港区机房，并新增AI算力部署区域；二是完全采购自建算力池的方式，采购4台国产AI算力服务器及配套设备"},` +
		`{"name":"标题偏移","value":"架构升级","block":3,"quote":"一是实施开发测试环境服务架构升级，将互联网业务区迁移至港区机房"},` +
		`{"name":"省略号拼接","value":"综合要求","block":4,"quote":"一是实施开发测试环境服务架构升级……三是采取统一采购公有云模型Token服务"},` +
		`{"name":"省略引文","value":"1. 实施开发测试环境服务架构升级，将互联网业务区迁移至港区机房，并新增AI算力部署区域；2. 六个月内完成正数开发测试环境升级相关工作"},` +
		`{"name":"幻觉引文","value":"瞎编的","block":4,"quote":"这段话在文档里根本不存在"}` +
		`]}`
	result, err := decodeExtraction(answer, req, blocks)
	if err != nil {
		t.Fatalf("decodeExtraction failed: %v", err)
	}
	// 1. Contiguous cross-block concatenated quote resolves to block 4 (index 61).
	if result.Fields[0].Source == nil || result.Fields[0].Block != 4 || result.Fields[0].Source.Index != 61 {
		t.Fatalf("expected cross-block match on block 4, got %#v", result.Fields[0])
	}
	// 2. Cited intro block 3 but quote is in block 4 -> corrected to block 4.
	if result.Fields[1].Source == nil || result.Fields[1].Block != 4 || result.Fields[1].Source.Index != 61 {
		t.Fatalf("expected nearby block correction to block 4, got %#v", result.Fields[1])
	}
	// 3. Ellipsis composite quote spanning block 4 and 6 resolves to block 4.
	if result.Fields[2].Source == nil || result.Fields[2].Block != 4 || result.Fields[2].Source.Index != 61 {
		t.Fatalf("expected ellipsis composite quote match on block 4, got %#v", result.Fields[2])
	}
	// 4. Omitted block/quote with verbatim clause in string value resolves to block 4.
	if result.Fields[3].Source == nil || result.Fields[3].Block != 4 || result.Fields[3].Source.Index != 61 || result.Fields[3].Quote == "" {
		t.Fatalf("expected verbatim value fallback match on block 4, got %#v", result.Fields[3])
	}
	// 5. Hallucinated quote must STILL be strictly rejected.
	if result.Fields[4].Source != nil || result.Fields[4].Block != 0 || result.Fields[4].Quote != "" {
		t.Fatalf("hallucinated quote was not rejected: %#v", result.Fields[4])
	}
}

func TestExtractionSuggestDecodeAndDigest(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 0, Markdown: "开发测试环境升级方案汇报"},
		{Index: 1, Markdown: "技术研发部 2026年10月"},
		{Index: 2, Markdown: "## 建设方案"},
		{Index: 3, Type: "table", Markdown: "| 套餐 | 费用 |\n| --- | --- |\n| 方案A | 25万 |"},
		{Index: 4, Markdown: "## 决策"},
		{Index: 5, Markdown: "建议会议同意采购4台国产AI算力服务器。"},
	}
	digest := buildDocumentDigest(blocks, 1000)
	if !strings.Contains(digest, "开发测试环境升级方案汇报") || !strings.Contains(digest, "## 决策") || !strings.Contains(digest, "套餐") {
		t.Fatalf("digest missing key sections: %s", digest)
	}

	req := ExtractionRequest{Mode: "suggest"}
	if err := req.validate(); err != nil {
		t.Fatalf("suggest validate failed: %v", err)
	}
	if _, err := req.snapshot(); err == nil {
		t.Fatal("suggest mode should not be persistable as template/batch snapshot")
	}

	raw := "```json\n" +
		`{"summary":"开发测试环境升级方案","suggestions":[{"name":"汇报部门","description":"牵头部门"},{"name":"汇报部门","description":"重复项"},{"name":"  "},{"name":"预算金额","description":"预计投资总额"}]}` +
		"\n```"
	res, err := decodeExtraction(raw, req, nil)
	if err != nil {
		t.Fatalf("decodeExtraction suggest failed: %v", err)
	}
	if res.Summary != "开发测试环境升级方案" || len(res.Suggestions) != 2 || res.Suggestions[0].Name != "汇报部门" || res.Suggestions[1].Name != "预算金额" {
		t.Fatalf("unexpected suggest result: %#v", res)
	}
}
