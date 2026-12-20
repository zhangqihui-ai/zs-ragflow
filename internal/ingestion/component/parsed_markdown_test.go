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

package component

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/parser/parser"
	"ragflow/internal/storage"
)

func TestRenderParsedMarkdown_OrderedBlocksAndCoordinates(t *testing.T) {
	items := []parser.DocItem{
		parser.TextItem{
			Text: "长电科技事件点评",
			Extra: map[string]any{
				"layout":      "title",
				"page_number": 1,
				"positions":   [][]float64{{1, 48, 460, 112, 206}},
			},
		},
		parser.TextItem{
			Text: "E = mc^2",
			Extra: map[string]any{
				"layout":      "equation",
				"page_number": 1,
			},
		},
		parser.TableItem{
			Table: &entity.TableData{
				Caption:    "基本数据",
				HeaderRows: 1,
				Grid: [][]entity.TableCell{
					{{Text: "指标"}, {Text: "数值"}},
					{{Text: "当前股价"}, {Text: "55.83"}},
				},
			},
			Positions: parser.Positions{
				parser.AbsoluteBox{PageNumber: 1, Left: 46, Right: 188, Top: 360, Bottom: 492},
			},
		},
		parser.ImageItem{
			Text: "市场表现走势图",
			Positions: parser.Positions{
				parser.AbsoluteBox{PageNumber: 2, Left: 50, Right: 200, Top: 100, Bottom: 300},
			},
		},
	}

	doc := renderParsedMarkdown(items, 2)
	if doc == nil {
		t.Fatal("expected parsed markdown document, got nil")
	}
	if !doc.Available {
		t.Fatal("expected Available = true")
	}
	if doc.PageCount != 2 {
		t.Fatalf("PageCount = %d, want 2", doc.PageCount)
	}
	if len(doc.Blocks) != 4 {
		t.Fatalf("len(Blocks) = %d, want 4", len(doc.Blocks))
	}

	if doc.Blocks[0].Markdown != "# 长电科技事件点评" || doc.Blocks[0].Layout != "heading" {
		t.Fatalf("unexpected heading block: %+v", doc.Blocks[0])
	}
	if len(doc.Blocks[0].Positions) != 1 || doc.Blocks[0].Positions[0][1] != 48 {
		t.Fatalf("unexpected heading positions: %+v", doc.Blocks[0].Positions)
	}
	if doc.Blocks[1].Markdown != "$$\nE = mc^2\n$$" || doc.Blocks[1].Layout != "equation" {
		t.Fatalf("unexpected equation block: %+v", doc.Blocks[1])
	}
	if !strings.Contains(doc.Blocks[2].Markdown, "| 指标 | 数值 |") || !strings.Contains(doc.Blocks[2].Markdown, "**基本数据**") {
		t.Fatalf("unexpected GFM table markdown: %q", doc.Blocks[2].Markdown)
	}
	if doc.Blocks[3].Markdown != "> [图片] 市场表现走势图" || doc.Blocks[3].Page != 2 {
		t.Fatalf("unexpected image block: %+v", doc.Blocks[3])
	}
	if !strings.Contains(doc.Markdown, "# 长电科技事件点评") || !strings.Contains(doc.Markdown, "> [图片] 市场表现走势图") {
		t.Fatalf("combined markdown missing expected blocks: %q", doc.Markdown)
	}
}

func TestRenderTableMarkdown_MergedCellsFallbackToHTML(t *testing.T) {
	td := &entity.TableData{
		HeaderRows: 1,
		Grid: [][]entity.TableCell{
			{{Text: "合并列", ColSpan: 2}, {Covered: true}},
			{{Text: "A"}, {Text: "B"}},
		},
	}
	got := renderTableMarkdown(td)
	if !strings.Contains(got, "<table") || !strings.Contains(got, `colspan="2"`) {
		t.Fatalf("expected HTML fallback for merged cells, got %q", got)
	}
}

func TestPersistParsedMarkdown_WritesToStorage(t *testing.T) {
	mem := storage.NewMemoryStorage()
	prev := SetStorageFactoryOverride
	SetStorageFactoryOverride = func() storage.Storage { return mem }
	defer func() { SetStorageFactoryOverride = prev }()

	ctx := context.Background()
	inputs := map[string]any{
		"doc_id": "doc-md-1",
		"kb_id":  "kb-md-1",
	}
	items := []parser.DocItem{
		parser.TextItem{Text: "第一章", Extra: map[string]any{"layout": "heading", "level": 2, "page_number": 1}},
		parser.TextItem{Text: "正文段落", Extra: map[string]any{"page_number": 1}},
	}
	persistParsedMarkdown(ctx, nil, inputs, parser.ParseResult{File: map[string]any{"page_count": 1}}, items)

	key := entity.ParsedMarkdownObjectKey("doc-md-1")
	if !mem.ObjExist(ctx, "kb-md-1", key) {
		t.Fatalf("expected persisted object %s in bucket kb-md-1", key)
	}
	raw, err := mem.Get(ctx, "kb-md-1", key)
	if err != nil {
		t.Fatalf("storage Get failed: %v", err)
	}
	var stored entity.ParsedMarkdownDocument
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if !stored.Available || len(stored.Blocks) != 2 || stored.Blocks[0].Markdown != "## 第一章" {
		t.Fatalf("unexpected stored artifact: %+v", stored)
	}
}

func TestRenderParsedMarkdown_SpreadsheetRowColumnPositions(t *testing.T) {
	items := []parser.DocItem{
		parser.TableItem{
			Sheet: "预算明细",
			Table: &entity.TableData{
				HeaderRows: 1,
				Grid: [][]entity.TableCell{
					{{Text: "项目"}, {Text: "金额"}},
					{{Text: "算力采购"}, {Text: "100万"}},
				},
			},
			Positions: parser.SpreadsheetPositions([][]float64{
				{1, 1, 1, 1, 2},
				{1, 2, 2, 1, 2},
			}),
			Extra: map[string]any{"sheet_index": 0},
		},
	}

	doc := renderParsedMarkdown(items, 0)
	if doc == nil || len(doc.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %+v", doc)
	}
	blk := doc.Blocks[0]
	if blk.Page != 0 {
		t.Fatalf("expected spreadsheet block Page=0, got %d", blk.Page)
	}
	if len(blk.Positions) != 2 || blk.Positions[0][0] != 1 || blk.Positions[1][1] != 2 {
		t.Fatalf("expected RowColumnBox positions preserved, got %+v", blk.Positions)
	}
	if !strings.Contains(blk.Markdown, "### 预算明细") || !strings.Contains(blk.Markdown, "| 项目 | 金额 |") {
		t.Fatalf("unexpected spreadsheet markdown: %q", blk.Markdown)
	}
}
