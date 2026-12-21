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
	"strings"
	"testing"
)

func TestExtractionConflictReview(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{{Page: 2, Markdown: "总金额100万元"}, {Page: 15, Markdown: "补充协议120万元"}}
	req := ExtractionRequest{Mode: "fields", Evidence: true, Fields: []ExtractionField{{Name: "金额", Type: "number"}}}
	got, err := decodeExtraction(`{"fields":[{"name":"金额","value":100,"block":1,"quote":"总金额100万元","resolved":true,"candidates":[{"value":120,"block":2,"quote":"补充协议120万元","source":{"page":1000}},{"value":"100","block":1,"quote":"总金额100万元"}]}]}`, req, blocks)
	if err != nil {
		t.Fatal(err)
	}
	v := got.Fields[0]
	if len(v.Candidates) != 2 || !unresolvedConflict(v) || v.Candidates[1].Source.Page != 15 || v.Match != exactMatch {
		t.Fatalf("bad candidates %#v", v)
	}
	db := setupServiceTestDB(t)
	if err = db.AutoMigrate(&entity.DocumentExtraction{}); err != nil {
		t.Fatal(err)
	}
	store := ExtractionStore{DB: db}
	ctx := documentTestContext(t.Context())
	if _, err = store.SaveDocumentExtraction(ctx, "doc", "kb", "", "待校对", req, got); err != nil {
		t.Fatal(err)
	}
	if _, err = store.saveReview(ctx, "doc", "已确认", *got); err == nil {
		t.Fatal("unresolved conflict confirmed")
	}
	got.Fields[0].Value = float64(120)
	got.Fields[0].Resolved = true
	got.Fields[0].Quote = "伪造"
	if _, err = store.saveReview(ctx, "doc", "已确认", *got); err != nil {
		t.Fatal(err)
	}
	row, err := store.GetDocumentExtraction(ctx, "doc")
	if err != nil {
		t.Fatal(err)
	}
	var saved ExtractionResult
	if err = json.Unmarshal(row.Result, &saved); err != nil {
		t.Fatal(err)
	}
	chosen := saved.Fields[0]
	if !chosen.Resolved || chosen.Value != float64(120) || chosen.Quote != "补充协议120万元" || chosen.Source.Page != 15 || len(chosen.Candidates) != 2 {
		t.Fatalf("failed to restore choice: %#v", chosen)
	}
}

func TestExtractionEvidenceQuality(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{{Page: 1, Markdown: "本次项目设备清单包含服务器"}, {Page: 2, Markdown: "交付地点为杭州"}}
	req := ExtractionRequest{Mode: "prompt", Evidence: true}
	got, err := decodeExtraction(`{"fields":[{"name":"摘要","value":"服务器","block":1,"quote":"本次项目设备清单包含服务器；这是不存在的虚构内容","match":"exact"},{"name":"清单","value":["服务器","杭州","虚构"],"item_blocks":[1,2,3],"item_quotes":["服务器","杭州","虚构"]}]}`, req, blocks)
	if err != nil {
		t.Fatal(err)
	}
	v := got.Fields[0]
	if v.Match != partialMatch || hasVerifiedEvidence(v) || strings.Contains(v.Quote, "虚构") || v.Quote == "" {
		t.Fatalf("unsupported quote %#v", v)
	}
	rows := got.Fields[1].Details
	if len(rows) != 3 || rows[0].Match != exactMatch || rows[1].Source.Page != 2 || rows[2].Match != unverified || rows[2].Source != nil {
		t.Fatalf("invalid row evidence %#v", rows)
	}
}

func TestExtractionEmptyResponse(t *testing.T) {
	for _, raw := range []string{`{"fields":[]}`, `{"fields":null}`, `{}`} {
		got, err := decodeExtraction(raw, ExtractionRequest{Mode: "prompt"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(got)
		if err != nil || !strings.Contains(string(b), `"fields":[]`) {
			t.Fatalf("empty result: %s %v", b, err)
		}
	}
}

func TestExtractionWindowConflictsAndDetails(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{{Page: 1, Markdown: "甲方公司；合同金额100万元；交付键盘"}, {Page: 2, Markdown: "乙方公司；合同金额120万元；交付电脑"}}
	req := ExtractionRequest{Mode: "prompt", Evidence: true}
	var parts []*ExtractionResult
	for _, raw := range []string{
		`{"fields":[{"name":"金额","value":100,"block":1,"quote":"合同金额100万元"},{"name":"联系人","value":{"名称":"甲方公司"},"details":[{"name":"名称","block":1,"quote":"甲方公司"}]},{"name":"清单","value":["键盘"],"item_blocks":[1],"item_quotes":["交付键盘"]}]}`,
		`{"fields":[{"name":"金额","value":120,"block":2,"quote":"合同金额120万元"},{"name":"联系人","value":{"名称":"乙方公司"},"details":[{"name":"名称","block":2,"quote":"乙方公司"}]},{"name":"清单","value":["电脑"],"item_blocks":[2],"item_quotes":["交付电脑"]}]}`,
	} {
		result, err := decodeExtraction(raw, req, blocks)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, result)
	}
	merged := mergeExtractionResults(req, parts)
	if !unresolvedConflict(merged.Fields[0]) || !unresolvedConflict(merged.Fields[1]) || unresolvedConflict(merged.Fields[2]) {
		t.Fatalf("bad conflict classification %#v", merged)
	}
	obj := &merged.Fields[1]
	applyFieldReview(obj, extractedValue{Value: map[string]any{"名称": "乙方公司"}})
	if unresolvedConflict(*obj) || obj.Details[0].Source.Page != 2 {
		t.Fatalf("wrong object evidence %#v", obj)
	}
	items := merged.Fields[2].Details
	if len(items) != 2 || items[0].Source.Page != 1 || items[1].Source.Page != 2 {
		t.Fatal("missing merged item evidence")
	}
	same := mergeExtractionResults(req, []*ExtractionResult{parts[0], parts[0]})
	if unresolvedConflict(same.Fields[0]) {
		t.Fatal("identical values flagged")
	}
}

func TestExtractionItemEvidenceAfterCoercion(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{{Page: 1, Markdown: "其他"}, {Page: 2, Markdown: "数量为12台"}}
	req := ExtractionRequest{Mode: "fields", Evidence: true, Fields: []ExtractionField{{Name: "数量", Type: "array", ItemType: "integer"}}}
	result, err := decodeExtraction(`{"fields":[{"name":"数量","value":["invalid",12],"item_blocks":[1,2],"item_quotes":["其他","数量为12台"]}]}`, req, blocks)
	if err != nil {
		t.Fatal(err)
	}
	v := result.Fields[0]
	if len(v.Details) != 1 || v.Details[0].Block != 2 || v.Details[0].Quote != "数量为12台" {
		t.Fatalf("misaligned evidence: %#v", v)
	}
}
