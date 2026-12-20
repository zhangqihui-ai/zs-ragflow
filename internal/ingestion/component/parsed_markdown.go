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
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/ingestion/component/globals"
	"ragflow/internal/parser/parser"
	"ragflow/internal/parser/tableutil"
)

const parsedMarkdownArtifactVersion = 1

// persistParsedMarkdown builds an ordered document-level Markdown artifact from
// the Parser stage's structured DocItems and stores it in object storage under
// (kbID, docID+".parsed.md.json"). Failures are logged and ignored so optional
// Markdown persistence never blocks core ingestion.
func persistParsedMarkdown(ctx context.Context, db *gorm.DB, inputs map[string]any, dispatched parser.ParseResult, items []parser.DocItem) {
	if len(items) == 0 {
		return
	}
	docID, _ := getString(inputs, "doc_id")
	if docID == "" {
		return
	}
	storageImpl := resolveStorage()
	if storageImpl == nil {
		return
	}
	kbID := globals.GlobalOrInput(ctx, inputs, "kb_id", "")
	if kbID == "" && db != nil {
		if doc, err := dao.NewDocumentDAO().GetByID(ctx, db, docID); err == nil && doc != nil {
			kbID = doc.KbID
		}
	}
	if kbID == "" {
		return
	}

	artifact := renderParsedMarkdown(items, int(parserPageCount(dispatched.File)))
	if artifact == nil || len(artifact.Blocks) == 0 {
		return
	}
	payload, err := json.Marshal(artifact)
	if err != nil {
		common.Warn(fmt.Sprintf("parser: marshal parsed markdown for %s failed: %v", docID, err))
		return
	}
	key := entity.ParsedMarkdownObjectKey(docID)
	if err := storageImpl.Put(ctx, kbID, key, payload); err != nil {
		common.Warn(fmt.Sprintf("parser: persist parsed markdown (%s/%s) failed: %v", kbID, key, err))
	}
}

// renderParsedMarkdown projects ordered parser DocItems into a standalone
// Markdown document alongside block-level source coordinates.
func renderParsedMarkdown(items []parser.DocItem, pageCount int) *entity.ParsedMarkdownDocument {
	blocks := make([]entity.ParsedMarkdownBlock, 0, len(items))
	parts := make([]string, 0, len(items))
	maxPage := pageCount

	for _, item := range items {
		block, ok := docItemToMarkdownBlock(item, len(blocks))
		if !ok {
			continue
		}
		if block.Page > maxPage {
			maxPage = block.Page
		}
		blocks = append(blocks, block)
		parts = append(parts, block.Markdown)
	}
	if len(blocks) == 0 {
		return nil
	}

	fullMarkdown := strings.Join(parts, "\n\n")
	return &entity.ParsedMarkdownDocument{
		Available:   true,
		Version:     parsedMarkdownArtifactVersion,
		Markdown:    fullMarkdown,
		Blocks:      blocks,
		PageCount:   maxPage,
		CharCount:   utf8.RuneCountInString(fullMarkdown),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

func docItemToMarkdownBlock(item parser.DocItem, index int) (entity.ParsedMarkdownBlock, bool) {
	if item == nil {
		return entity.ParsedMarkdownBlock{}, false
	}

	switch typed := item.(type) {
	case parser.TextItem:
		md, layout := formatTextBlockMarkdown(typed.Text, typed.Extra)
		if md == "" {
			return entity.ParsedMarkdownBlock{}, false
		}
		positions, isSpreadsheet := extractMarkdownPositions(nil, typed.Extra)
		page := 0
		if !isSpreadsheet {
			page = extractMarkdownPage(positions, typed.Extra)
		}
		return entity.ParsedMarkdownBlock{
			Index:     index,
			Type:      parser.DocTypeText,
			Layout:    layout,
			Page:      page,
			Positions: positions,
			Markdown:  md,
		}, true

	case parser.TableItem:
		md := renderTableMarkdown(typed.Table)
		if md == "" {
			if rawText, _ := typed.Extra["text"].(string); strings.TrimSpace(rawText) != "" {
				md = strings.TrimSpace(rawText)
			}
		}
		if md == "" {
			return entity.ParsedMarkdownBlock{}, false
		}
		if typed.Sheet != "" && !strings.HasPrefix(md, "### ") {
			md = fmt.Sprintf("### %s\n\n%s", strings.TrimSpace(typed.Sheet), md)
		}
		positions, isSpreadsheet := extractMarkdownPositions(typed.Positions, typed.Extra)
		page := 0
		if !isSpreadsheet {
			page = extractMarkdownPage(positions, typed.Extra)
		}
		return entity.ParsedMarkdownBlock{
			Index:     index,
			Type:      parser.DocTypeTable,
			Layout:    "table",
			Page:      page,
			Positions: positions,
			Markdown:  md,
		}, true

	case parser.ImageItem:
		md := formatImageBlockMarkdown(typed.Text)
		if md == "" {
			return entity.ParsedMarkdownBlock{}, false
		}
		positions, isSpreadsheet := extractMarkdownPositions(typed.Positions, typed.Extra)
		page := 0
		if !isSpreadsheet {
			page = extractMarkdownPage(positions, typed.Extra)
		}
		return entity.ParsedMarkdownBlock{
			Index:     index,
			Type:      parser.DocTypeImage,
			Layout:    "figure",
			Page:      page,
			Positions: positions,
			Markdown:  md,
		}, true

	default:
		m := item.ToMap()
		if len(m) == 0 {
			return entity.ParsedMarkdownBlock{}, false
		}
		docType, _ := m[parser.DocTypeKey].(string)
		if docType == "" {
			docType = parser.DocTypeText
		}
		positions, isSpreadsheet := extractMarkdownPositions(nil, m)
		page := 0
		if !isSpreadsheet {
			page = extractMarkdownPage(positions, m)
		}
		if td, ok := m["table"].(*entity.TableData); ok && td != nil {
			md := renderTableMarkdown(td)
			if md == "" {
				return entity.ParsedMarkdownBlock{}, false
			}
			return entity.ParsedMarkdownBlock{
				Index:     index,
				Type:      parser.DocTypeTable,
				Layout:    "table",
				Page:      page,
				Positions: positions,
				Markdown:  md,
			}, true
		}
		text, _ := m["text"].(string)
		if docType == parser.DocTypeImage {
			return entity.ParsedMarkdownBlock{
				Index:     index,
				Type:      parser.DocTypeImage,
				Layout:    "figure",
				Page:      page,
				Positions: positions,
				Markdown:  formatImageBlockMarkdown(text),
			}, true
		}
		md, layout := formatTextBlockMarkdown(text, m)
		if md == "" {
			return entity.ParsedMarkdownBlock{}, false
		}
		return entity.ParsedMarkdownBlock{
			Index:     index,
			Type:      docType,
			Layout:    layout,
			Page:      page,
			Positions: positions,
			Markdown:  md,
		}, true
	}
}

func formatTextBlockMarkdown(raw string, extra map[string]any) (string, string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", ""
	}
	layout := normalizeBlockLayout(extra)
	switch layout {
	case "heading":
		if strings.HasPrefix(text, "#") {
			return text, layout
		}
		level := extractHeadingLevel(extra)
		return strings.Repeat("#", level) + " " + strings.ReplaceAll(text, "\n", " "), layout
	case "equation":
		if strings.HasPrefix(text, "$$") || (strings.HasPrefix(text, "$") && strings.HasSuffix(text, "$")) {
			return text, layout
		}
		return "$$\n" + text + "\n$$", layout
	case "code":
		if strings.HasPrefix(text, "```") {
			return text, layout
		}
		return "```\n" + text + "\n```", layout
	case "quote":
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, ">") {
				lines[i] = "> " + trimmed
			}
		}
		return strings.Join(lines, "\n"), layout
	default:
		return text, layout
	}
}

func formatImageBlockMarkdown(caption string) string {
	trimmed := strings.TrimSpace(caption)
	if trimmed == "" {
		return "> [图片]"
	}
	lines := strings.Split(trimmed, "\n")
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i == 0 {
			out = append(out, "> [图片] "+line)
		} else {
			out = append(out, "> "+line)
		}
	}
	if len(out) == 0 {
		return "> [图片]"
	}
	return strings.Join(out, "\n")
}

func normalizeBlockLayout(extra map[string]any) string {
	if extra == nil {
		return ""
	}
	raw, _ := extra["layout"].(string)
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "title", "heading", "section_header", "header", "h1", "h2", "h3", "h4", "h5", "h6":
		return "heading"
	case "equation", "formula", "math":
		return "equation"
	case "code", "code_block":
		return "code"
	case "quote", "blockquote":
		return "quote"
	case "list", "list_item":
		return "list"
	case "figure", "image", "picture":
		return "figure"
	default:
		return ""
	}
}

func extractHeadingLevel(extra map[string]any) int {
	if extra != nil {
		if raw, ok := extra["level"]; ok {
			if n, ok := intFromAny(raw); ok && n >= 1 && n <= 6 {
				return n
			}
		}
		if rawLayout, ok := extra["layout"].(string); ok {
			lower := strings.ToLower(strings.TrimSpace(rawLayout))
			if lower == "title" {
				return 1
			}
			if len(lower) == 2 && lower[0] == 'h' && lower[1] >= '1' && lower[1] <= '6' {
				return int(lower[1] - '0')
			}
		}
	}
	return 2
}

// renderTableMarkdown emits a clean GFM pipe table for regular grids, or falls
// back to canonical HTML <table> markup when merged cells (colspan/rowspan)
// are present so no structural fidelity is lost.
func renderTableMarkdown(td *entity.TableData) string {
	if td == nil || len(td.Grid) == 0 {
		return ""
	}
	hasMerged := false
	maxCols := 0
	for _, row := range td.Grid {
		if len(row) > maxCols {
			maxCols = len(row)
		}
		for _, cell := range row {
			if cell.Covered || cell.ColSpan > 1 || cell.RowSpan > 1 {
				hasMerged = true
				break
			}
		}
		if hasMerged {
			break
		}
	}
	if maxCols == 0 {
		return ""
	}
	if hasMerged {
		return strings.TrimSpace(tableutil.RenderTableHTML(td))
	}

	var sb strings.Builder
	if caption := strings.TrimSpace(td.Caption); caption != "" {
		sb.WriteString("**")
		sb.WriteString(caption)
		sb.WriteString("**\n\n")
	}

	writeRow := func(row []entity.TableCell) {
		sb.WriteString("|")
		for c := 0; c < maxCols; c++ {
			val := ""
			if c < len(row) {
				val = escapeMarkdownTableCell(row[c].Text)
			}
			sb.WriteString(" ")
			sb.WriteString(val)
			sb.WriteString(" |")
		}
		sb.WriteString("\n")
	}

	// GFM requires a header row followed by a delimiter row.
	writeRow(td.Grid[0])
	sb.WriteString("|")
	for c := 0; c < maxCols; c++ {
		sb.WriteString(" --- |")
	}
	sb.WriteString("\n")
	for r := 1; r < len(td.Grid); r++ {
		writeRow(td.Grid[r])
	}
	return strings.TrimRight(sb.String(), "\n")
}

func escapeMarkdownTableCell(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", "<br>")
	return s
}

func isSpreadsheetExtra(extra map[string]any) bool {
	if extra == nil {
		return false
	}
	if v, ok := extra["sheet_index"]; ok && v != nil {
		return true
	}
	if s, ok := extra["sheet"].(string); ok && s != "" {
		return true
	}
	return false
}

func extractMarkdownPositions(typed parser.Positions, extra map[string]any) ([][]int, bool) {
	if len(typed) > 0 {
		if rows, isSheet := positionsFromTyped(typed); len(rows) > 0 {
			return rows, isSheet
		}
	}
	if extra == nil {
		return nil, false
	}
	isSheet := isSpreadsheetExtra(extra)
	for _, key := range []string{"positions", "_pdf_positions"} {
		if raw, exists := extra[key]; exists && raw != nil {
			if rows := positionsFromAny(raw); len(rows) > 0 {
				return rows, isSheet
			}
		}
	}
	return nil, isSheet
}

func positionsFromTyped(typed parser.Positions) ([][]int, bool) {
	out := make([][]int, 0, len(typed))
	isSheet := false
	for _, entry := range typed {
		if entry == nil {
			continue
		}
		switch p := entry.(type) {
		case parser.AbsoluteBox:
			if p.PageNumber > 0 {
				out = append(out, []int{
					p.PageNumber,
					int(math.Round(p.Left)),
					int(math.Round(p.Right)),
					int(math.Round(p.Top)),
					int(math.Round(p.Bottom)),
				})
			}
		case parser.RowColumnBox:
			isSheet = true
			if p.Sheet > 0 {
				out = append(out, []int{p.Sheet, p.R0, p.R1, p.C0, p.C1})
			}
		}
	}
	return out, isSheet
}

func positionsFromAny(raw any) [][]int {
	switch v := raw.(type) {
	case [][]int:
		out := make([][]int, 0, len(v))
		for _, row := range v {
			if len(row) >= 5 && row[0] > 0 {
				out = append(out, []int{row[0], row[1], row[2], row[3], row[4]})
			}
		}
		return out
	case [][]float64:
		out := make([][]int, 0, len(v))
		for _, row := range v {
			if len(row) >= 5 && row[0] > 0 {
				out = append(out, []int{
					int(row[0]),
					int(math.Round(row[1])),
					int(math.Round(row[2])),
					int(math.Round(row[3])),
					int(math.Round(row[4])),
				})
			}
		}
		return out
	case [][]any:
		out := make([][]int, 0, len(v))
		for _, row := range v {
			if tuple, ok := positionTupleFromSlice(row); ok {
				out = append(out, tuple)
			}
		}
		return out
	case []any:
		if len(v) == 0 {
			return nil
		}
		out := make([][]int, 0, len(v))
		for _, elem := range v {
			switch sub := elem.(type) {
			case []any:
				if tuple, ok := positionTupleFromSlice(sub); ok {
					out = append(out, tuple)
				}
			case []float64:
				if len(sub) >= 5 && sub[0] > 0 {
					out = append(out, []int{
						int(sub[0]),
						int(math.Round(sub[1])),
						int(math.Round(sub[2])),
						int(math.Round(sub[3])),
						int(math.Round(sub[4])),
					})
				}
			case []int:
				if len(sub) >= 5 && sub[0] > 0 {
					out = append(out, []int{sub[0], sub[1], sub[2], sub[3], sub[4]})
				}
			}
		}
		if len(out) > 0 {
			return out
		}
		if len(v)%5 == 0 {
			for i := 0; i < len(v); i += 5 {
				if tuple, ok := positionTupleFromSlice(v[i : i+5]); ok {
					out = append(out, tuple)
				}
			}
			return out
		}
	}
	return nil
}

func positionTupleFromSlice(row []any) ([]int, bool) {
	if len(row) < 5 {
		return nil, false
	}
	page, ok0 := intFromAny(row[0])
	x1, ok1 := floatFromAny(row[1])
	x2, ok2 := floatFromAny(row[2])
	y1, ok3 := floatFromAny(row[3])
	y2, ok4 := floatFromAny(row[4])
	if !ok0 || !ok1 || !ok2 || !ok3 || !ok4 || page <= 0 {
		return nil, false
	}
	return []int{page, int(math.Round(x1)), int(math.Round(x2)), int(math.Round(y1)), int(math.Round(y2))}, true
}

func extractMarkdownPage(positions [][]int, extra map[string]any) int {
	if len(positions) > 0 && len(positions[0]) > 0 && positions[0][0] > 0 {
		return positions[0][0]
	}
	if extra != nil {
		for _, key := range []string{"page_number", "page", "page_num"} {
			if raw, exists := extra[key]; exists {
				if n, ok := intFromAny(raw); ok && n > 0 {
					return n
				}
			}
		}
	}
	return 0
}

func intFromAny(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case int32:
		return int(n), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return int(n), true
	case float32:
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func floatFromAny(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return f, true
		}
	}
	return 0, false
}
