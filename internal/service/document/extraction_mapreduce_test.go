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
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ragflow/internal/entity"
)

func TestPartitionExtractionWindowsPageAwareAndOversizedBlock(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 0, Page: 1, Markdown: strings.Repeat("第一页合同条款内容。", 25)},
		{Index: 1, Page: 1, Markdown: strings.Repeat("第一页补充说明文字。", 25)},
		{Index: 2, Page: 2, Markdown: strings.Repeat("第二页金额与付款明细。", 25)},
		{Index: 3, Page: 3, Markdown: strings.Repeat("第三页违约责任与签字。\n", 45)},
	}
	budget := extractionBudget{BlockTokens: 420, BlockBytes: 4096}
	windows, err := partitionExtractionWindows(blocks, budget)
	if err != nil {
		t.Fatalf("partitionExtractionWindows failed: %v", err)
	}
	if len(windows) < 3 {
		t.Fatalf("expected at least 3 windows for small budget, got %d", len(windows))
	}

	// Verify global 1-based block numbers are preserved and cover all blocks.
	seenBlocks := map[int]bool{}
	for i, w := range windows {
		if w.Index != i+1 {
			t.Fatalf("window %d has wrong Index %d", i, w.Index)
		}
		if len(w.Blocks) == 0 {
			t.Fatalf("window %d has no blocks", i)
		}
		for _, b := range w.Blocks {
			if b.Block < 1 || b.Block > len(blocks) {
				t.Fatalf("invalid global block number %d", b.Block)
			}
			seenBlocks[b.Block] = true
		}
	}
	for b := 1; b <= len(blocks); b++ {
		if !seenBlocks[b] {
			t.Fatalf("block %d missing from partitioned windows", b)
		}
	}
}

func TestRunExtractionWindowsMapReduceMergeAndEvidence(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 10, Page: 1, Markdown: "甲方：彩虹教育科技有限公司，合同编号 HT-2026-01。", Positions: [][]int{{1, 10, 20, 30, 40}}},
		{Index: 11, Page: 2, Markdown: "付款节点一：首付款 50000 元；标签：教育、年度框架。", Positions: [][]int{{2, 10, 20, 30, 40}}},
		{Index: 12, Page: 3, Markdown: "付款节点二：尾款 135000 元；合同总金额 185000 元；乙方联系人：张三，电话 13800001111。", Positions: [][]int{{3, 10, 20, 30, 40}}},
	}

	req := ExtractionRequest{
		Mode:     "fields",
		Evidence: true,
		Explain:  true,
		Fields: []ExtractionField{
			{Name: "甲方", Type: "string", Required: true},
			{Name: "总金额", Type: "number"},
			{Name: "标签", Type: "array", ItemType: "string"},
			{
				Name:     "付款明细",
				Type:     "array",
				ItemType: "object",
				Children: []ExtractionField{
					{Name: "阶段", Type: "string"},
					{Name: "金额", Type: "integer"},
				},
			},
			{
				Name: "乙方信息",
				Type: "object",
				Children: []ExtractionField{
					{Name: "联系人", Type: "string"},
					{Name: "电话", Type: "string"},
				},
			},
		},
	}

	windows := []extractionWindow{
		{
			Index: 1, StartBlock: 1, EndBlock: 2, StartPage: 1, EndPage: 2,
			Blocks: []extractionInputBlock{
				{Block: 1, Page: 1, Text: blocks[0].Markdown},
				{Block: 2, Page: 2, Text: blocks[1].Markdown},
			},
		},
		{
			OverlapBlock: 2, Index: 2, StartBlock: 2, EndBlock: 3, StartPage: 2, EndPage: 3,
			Blocks: []extractionInputBlock{
				{Block: 2, Page: 2, Text: blocks[1].Markdown},
				{Block: 3, Page: 3, Text: blocks[2].Markdown},
			},
		},
	}

	var calls atomic.Int32
	callModel := func(_ context.Context, instruction, payload string) (string, error) {
		calls.Add(1)
		if strings.Contains(instruction, "第 1/2 个分片") {
			return `{"fields":[` +
				`{"name":"甲方","value":"彩虹教育科技有限公司","block":1,"quote":"甲方：彩虹教育科技有限公司","explanation":"首页写明甲方"},` +
				`{"name":"总金额","value":null},` +
				`{"name":"标签","item_blocks":[2,2],"value":["教育","年度框架"],"block":2,"quote":"标签：教育、年度框架"},` +
				`{"name":"付款明细","value":[{"阶段":"首付款","金额":50000}],"block":2,"quote":"首付款 50000 元"},` +
				`{"name":"乙方信息","value":{"联系人":null,"电话":null}}` +
				`]}`, nil
		}
		if strings.Contains(instruction, "第 2/2 个分片") {
			// Window 2 overlaps block 2 (producing a duplicate item in 付款明细 & 标签)
			// and supplies 总金额 and 乙方信息 from block 3, plus an unverified 甲方 guess.
			return `{"fields":[` +
				`{"name":"甲方","value":"彩虹教育","block":3,"quote":"不存在的引用"},` +
				`{"name":"总金额","value":185000,"block":3,"quote":"合同总金额 185000 元","explanation":"第三页明确总金额"},` +
				`{"name":"标签","item_blocks":[2,3],"value":["年度框架","重点项目"],"block":2,"quote":"标签：教育、年度框架"},` +
				`{"name":"付款明细","item_blocks":[2,3],"value":[{"阶段":"首付款","金额":50000},{"阶段":"尾款","金额":135000}],"block":3,"quote":"尾款 135000 元"},` +
				`{"name":"乙方信息","value":{"联系人":"张三","电话":"13800001111"},"block":3,"quote":"乙方联系人：张三，电话 13800001111"}` +
				`]}`, nil
		}
		return "", errors.New("unexpected instruction: " + instruction)
	}

	var (
		progMu   sync.Mutex
		progress []ExtractionProgress
	)
	res, err := runExtractionWindows(context.Background(), req, "base", blocks, windows, callModel, func(p ExtractionProgress) {
		progMu.Lock()
		progress = append(progress, p)
		progMu.Unlock()
	})
	if err != nil {
		t.Fatalf("runExtractionWindows failed: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", calls.Load())
	}
	if len(res.Fields) != 5 {
		t.Fatalf("expected 5 fields, got %d", len(res.Fields))
	}

	// 1. Scalar evidence-first: verified 甲方 from block 1 beats unverified 甲方 from window 2.
	party := res.Fields[0]
	if party.Value != "彩虹教育科技有限公司" || party.Block != 1 || party.Source == nil || party.Source.Page != 1 || party.Source.Index != 10 {
		t.Fatalf("unexpected party merge: %#v", party)
	}

	// 2. Scalar from window 2 keeps global block 3 & page 3 evidence.
	total := res.Fields[1]
	if total.Value != float64(185000) || total.Block != 3 || total.Source == nil || total.Source.Page != 3 {
		t.Fatalf("unexpected total merge: %#v", total)
	}

	// 3. Primitive array union + dedup in document order.
	tags := res.Fields[2]
	wantTags := []any{"教育", "年度框架", "重点项目"}
	if !reflect.DeepEqual(tags.Value, wantTags) || tags.Source == nil || tags.Block != 2 {
		t.Fatalf("unexpected tags merge: %#v", tags)
	}

	// 4. Object array union + dedup removes duplicate 首付款 row from overlap.
	payments := res.Fields[3]
	gotPayJSON, _ := json.Marshal(payments.Value)
	wantPayJSON := `[{"金额":50000,"阶段":"首付款"},{"金额":135000,"阶段":"尾款"}]`
	if string(gotPayJSON) != wantPayJSON || payments.Source == nil || payments.Block != 2 {
		t.Fatalf("unexpected payments merge: %s, source=%#v", gotPayJSON, payments.Source)
	}

	// 5. Object merge preserves non-null fields and verified block 3 source.
	partyB := res.Fields[4]
	gotObj, ok := partyB.Value.(map[string]any)
	if !ok || gotObj["联系人"] != "张三" || gotObj["电话"] != "13800001111" || partyB.Source == nil || partyB.Block != 3 {
		t.Fatalf("unexpected object merge: %#v", partyB)
	}

	// Verify progress stages: extracting(0/2) -> extracting(1/2) -> extracting(2/2) -> merging -> done.
	stages := make([]string, 0, len(progress))
	for _, p := range progress {
		stages = append(stages, p.Stage)
	}
	if len(stages) < 5 || stages[0] != "extracting" || stages[len(stages)-2] != "merging" || stages[len(stages)-1] != "done" {
		t.Fatalf("unexpected progress stages: %#v", progress)
	}
}

func TestRunExtractionWindowsPromptModeMerge(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 0, Page: 1, Markdown: "客户名称：星河科技"},
		{Index: 1, Page: 2, Markdown: "客户名称：星河科技有限公司；风险点：交付延期"},
	}
	req := ExtractionRequest{Mode: "prompt", Prompt: "提取客户名称和风险点", Evidence: true}
	windows := []extractionWindow{
		{Index: 1, StartBlock: 1, EndBlock: 1, Blocks: []extractionInputBlock{{Block: 1, Page: 1, Text: blocks[0].Markdown}}},
		{Index: 2, StartBlock: 2, EndBlock: 2, Blocks: []extractionInputBlock{{Block: 2, Page: 2, Text: blocks[1].Markdown}}},
	}
	callModel := func(_ context.Context, instruction, _ string) (string, error) {
		if strings.Contains(instruction, "第 1/2") {
			return `{"fields":[{"name":"客户名称","value":"星河科技","block":1,"quote":"客户名称：星河科技"}]}`, nil
		}
		return `{"fields":[{"name":"客户名称","value":"星河科技有限公司","block":2,"quote":"客户名称：星河科技有限公司"},{"name":"风险点","value":"交付延期","block":2,"quote":"风险点：交付延期"}]}`, nil
	}
	res, err := runExtractionWindows(context.Background(), req, "base", blocks, windows, callModel, nil)
	if err != nil {
		t.Fatalf("prompt mode merge failed: %v", err)
	}
	if len(res.Fields) != 2 {
		t.Fatalf("expected 2 merged fields, got %#v", res.Fields)
	}
	// Longer containing verified string wins over abbreviation.
	if res.Fields[0].Value != "星河科技有限公司" || res.Fields[0].Block != 2 {
		t.Fatalf("expected fuller company name, got %#v", res.Fields[0])
	}
	if res.Fields[1].Value != "交付延期" || res.Fields[1].Block != 2 {
		t.Fatalf("expected 风险点 from window 2, got %#v", res.Fields[1])
	}
}

func TestRunExtractionWindowsErrorCancelsSiblings(t *testing.T) {
	blocks := []entity.ParsedMarkdownBlock{
		{Index: 0, Page: 1, Markdown: "a"},
		{Index: 1, Page: 2, Markdown: "b"},
	}
	req := ExtractionRequest{
		Mode:   "fields",
		Fields: []ExtractionField{{Name: "a", Type: "string"}},
	}
	windows := []extractionWindow{
		{Index: 1, StartBlock: 1, EndBlock: 1, Blocks: []extractionInputBlock{{Block: 1, Page: 1, Text: "a"}}},
		{Index: 2, StartBlock: 2, EndBlock: 2, Blocks: []extractionInputBlock{{Block: 2, Page: 2, Text: "b"}}},
	}
	_, err := runExtractionWindows(context.Background(), req, "base", blocks, windows, func(ctx context.Context, instruction, _ string) (string, error) {
		if strings.Contains(instruction, "第 1/2") {
			return "", errors.New("model error")
		}
		<-ctx.Done()
		return "", ctx.Err()
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "model error") {
		t.Fatalf("expected model error, got %v", err)
	}
}

func TestCompactBlockForLLMAndNoEscapeJSON(t *testing.T) {
	rawHTML := `<table><caption>1-4 河南省主要统计指标占全国比重</caption><tr><th>指标</th><th>2019年</th></tr><tr><td>生产总值</td><td>5.5%</td></tr><tr><td></td><td></td></tr></table>`
	compact := compactBlockForLLM(rawHTML)
	if strings.Contains(compact, "<td") || strings.Contains(compact, "<tr") {
		t.Fatalf("HTML tags not compacted: %s", compact)
	}
	if !strings.Contains(compact, "1-4 河南省主要统计指标占全国比重") || !strings.Contains(compact, "生产总值 | 5.5%") {
		t.Fatalf("table content lost during compaction: %s", compact)
	}
	// Quote extracted from compacted table must still match original raw HTML block!
	if !quoteMatchesBlock(rawHTML, "生产总值 | 5.5%") {
		t.Fatalf("quote from compacted table failed to match raw HTML block")
	}

	encoded, err := marshalJSONNoEscape(map[string]string{"text": "<table><tr><td>A & B</td></tr></table>"})
	if err != nil {
		t.Fatalf("marshalJSONNoEscape failed: %v", err)
	}
	if strings.Contains(string(encoded), `\u003c`) || strings.Contains(string(encoded), `\u003e`) || strings.Contains(string(encoded), `\u0026`) {
		t.Fatalf("unexpected HTML escape sequences in JSON: %s", encoded)
	}

	// Verify 256K-context models still cap per-window tokens cleanly.
	budget := computeExtractionBudget(256000, "sys", ExtractionRequest{Mode: "fields"})
	if budget.BlockTokens > maxExtractionWindowTokens {
		t.Fatalf("expected capped window tokens <= %d, got %d", maxExtractionWindowTokens, budget.BlockTokens)
	}

	// Verify single object coerced to 1-element array when field type is array(object).
	arrField := ExtractionField{
		Name:     "items",
		Type:     "array",
		ItemType: "object",
		Children: []ExtractionField{{Name: "k", Type: "string"}},
	}
	got := typedValue(arrField, map[string]any{"k": "v"})
	rows, ok := got.([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("expected single object wrapped as 1-element array, got %#v", got)
	}
}

func TestArrayMergeOnlyRemovesProvenOverlap(t *testing.T) {
	for _, tc := range []struct {
		name    string
		overlap int
		refs    []int
		want    int
	}{
		{"one copy per matching occurrence", 2, []int{2, 2, 2, 3}, 5},
		{"distinct blocks", 2, []int{3, 3, 3, 3}, 7},
		{"same block split without overlap", 0, []int{2, 2, 2, 2}, 7},
		{"missing provenance", 2, nil, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []string{"fields", "prompt"} {
				row := map[string]any{"price": float64(50000)}
				windows := []extractionWindow{{Index: 1}, {Index: 2, OverlapBlock: tc.overlap}}
				parts := []*ExtractionResult{
					{Fields: []extractedValue{{Name: "rows", Value: []any{row, row, row}, ItemBlocks: []int{1, 2, 2}}}},
					{Fields: []extractedValue{{Name: "rows", Value: []any{row, row, row, row}, ItemBlocks: tc.refs}}},
				}
				removeOverlapCopies(windows, parts)
				got := mergeExtractionResults(ExtractionRequest{Mode: mode, Fields: []ExtractionField{{Name: "rows", Type: "array"}}}, parts).Fields[0]
				if len(got.Value.([]any)) != tc.want || len(got.ItemBlocks) != tc.want {
					t.Fatalf("%s: %#v", mode, got)
				}
			}
		})
	}
}
