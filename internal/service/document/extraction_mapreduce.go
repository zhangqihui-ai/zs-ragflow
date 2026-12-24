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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/tokenizer"
)

const (
	defaultExtractionContextTokens = 32768
	maxExtractionWindowTokens      = 24000
	maxExtractionPayloadBytes      = 96 * 1024
	minExtractionWindowTokens      = 512
	minExtractionWindowBytes       = 8 * 1024
	maxExtractionWindows           = 64
	extractionMapConcurrency       = 4
)

var (
	htmlTableRowEndPattern  = regexp.MustCompile(`(?i)</(?:tr|caption)>`)
	htmlTableCellEndPattern = regexp.MustCompile(`(?i)</(?:td|th)>`)
	htmlBreakTagPattern     = regexp.MustCompile(`(?i)<br\s*/?>`)
)

// marshalJSONNoEscape encodes JSON without Go's default HTML-escaping of '<',
// '>', and '&', preventing massive \u003c/\u003e token inflation on HTML/XML
// content sent to LLMs.
func marshalJSONNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// compactBlockForLLM converts verbose HTML tables into compact pipe-delimited
// lines before sending text to the LLM. The original parsed block Markdown is
// kept untouched for source highlighting; normalizeForQuoteMatch strips both
// HTML tags and pipe characters so quotes remain verifiable against the source.
func compactBlockForLLM(text string) string {
	if !strings.Contains(text, "<") {
		return text
	}
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "<table") && !strings.Contains(lower, "<tr") && !strings.Contains(lower, "<td") && !strings.Contains(lower, "<th") {
		return text
	}
	s := htmlBreakTagPattern.ReplaceAllString(text, " ")
	s = htmlTableCellEndPattern.ReplaceAllString(s, " | ")
	s = htmlTableRowEndPattern.ReplaceAllString(s, "\n")
	s = htmlTagPattern.ReplaceAllString(s, "")
	s = html.UnescapeString(s)

	rawLines := strings.Split(s, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		parts := strings.Split(line, "|")
		cleaned := make([]string, 0, len(parts))
		nonEmpty := 0
		for _, p := range parts {
			cell := strings.Join(strings.Fields(strings.TrimSpace(p)), " ")
			if cell != "" {
				nonEmpty++
				cleaned = append(cleaned, cell)
			}
		}
		if nonEmpty == 0 {
			continue
		}
		lines = append(lines, strings.Join(cleaned, " | "))
	}
	if len(lines) == 0 {
		return text
	}
	return strings.Join(lines, "\n")
}

// ExtractionProgress reports real-time progress during single-document or
// Map-Reduce long-document extraction.
type ExtractionProgress struct {
	Stage       string `json:"stage"`
	Message     string `json:"message"`
	Completed   int    `json:"completed"`
	Total       int    `json:"total"`
	WindowIndex int    `json:"window_index,omitempty"`
	StartPage   int    `json:"start_page,omitempty"`
	EndPage     int    `json:"end_page,omitempty"`
	StartBlock  int    `json:"start_block,omitempty"`
	EndBlock    int    `json:"end_block,omitempty"`
	TotalBlocks int    `json:"total_blocks,omitempty"`
	FoundFields int    `json:"found_fields,omitempty"`
}

type extractionInputBlock struct {
	Block int    `json:"block"`
	Page  int    `json:"page,omitempty"`
	Text  string `json:"text"`
}

type extractionWindow struct {
	OverlapBlock int
	Index        int
	StartBlock   int
	EndBlock     int
	StartPage    int
	EndPage      int
	Blocks       []extractionInputBlock
}

type extractionBudget struct {
	BlockTokens int
	BlockBytes  int
}

func computeExtractionBudget(contextLength int, instruction string, req ExtractionRequest) extractionBudget {
	ctxTokens := contextLength
	if ctxTokens <= 0 {
		ctxTokens = defaultExtractionContextTokens
	}
	outputReserve := min(4096, ctxTokens/4)
	totalInputBudget := min(ctxTokens-outputReserve, int(float64(ctxTokens)*0.75))
	// Cap per-window tokens so very large context models (e.g. 256K mini models)
	// still use focused Map-Reduce windows instead of losing recall in a 180K+
	// token wall of dense tables.
	totalInputBudget = min(totalInputBudget, maxExtractionWindowTokens)

	reqCopy := req
	reqCopy.Stream = false
	reqJSON, _ := marshalJSONNoEscape(reqCopy)
	overheadTokens := tokenizer.NumTokensFromString(instruction) + tokenizer.NumTokensFromString(string(reqJSON)) + 256

	blockTokens := totalInputBudget - overheadTokens
	if blockTokens < minExtractionWindowTokens {
		blockTokens = minExtractionWindowTokens
	}

	blockBytes := maxExtractionPayloadBytes - len(reqJSON) - 1024
	if blockBytes < minExtractionWindowBytes {
		blockBytes = minExtractionWindowBytes
	}

	return extractionBudget{
		BlockTokens: blockTokens,
		BlockBytes:  blockBytes,
	}
}

func estimateInputBlockCost(b extractionInputBlock) (tokens int, bytes int) {
	raw, _ := marshalJSONNoEscape(b)
	return tokenizer.NumTokensFromString(b.Text) + 12, len(raw) + 2
}

// splitOversizedBlock breaks a single huge block into budget-fitting pieces
// while keeping the original 1-based global Block number and Page so quote
// matching against allBlocks[block-1] still resolves exact source coordinates.
func splitOversizedBlock(b extractionInputBlock, budget extractionBudget) []extractionInputBlock {
	toks, size := estimateInputBlockCost(b)
	if toks <= budget.BlockTokens && size <= budget.BlockBytes {
		return []extractionInputBlock{b}
	}

	targetTokens := max(256, int(float64(budget.BlockTokens)*0.85))
	targetBytes := max(4096, int(float64(budget.BlockBytes)*0.85))

	paragraphs := strings.Split(b.Text, "\n")
	var out []extractionInputBlock
	var buf strings.Builder

	flush := func() {
		text := strings.TrimSpace(buf.String())
		if text != "" {
			out = append(out, extractionInputBlock{
				Block: b.Block,
				Page:  b.Page,
				Text:  text,
			})
		}
		buf.Reset()
	}

	appendRuneSlices := func(segment string) {
		runes := []rune(segment)
		start := 0
		for start < len(runes) {
			// Estimate step size conservatively by both byte and token limit.
			end := min(len(runes), start+max(64, targetTokens))
			for end > start+1 {
				candidate := string(runes[start:end])
				cTok, cSize := estimateInputBlockCost(extractionInputBlock{Block: b.Block, Page: b.Page, Text: candidate})
				if cTok <= targetTokens && cSize <= targetBytes {
					break
				}
				end = start + (end-start)/2
			}
			piece := strings.TrimSpace(string(runes[start:end]))
			if piece != "" {
				out = append(out, extractionInputBlock{
					Block: b.Block,
					Page:  b.Page,
					Text:  piece,
				})
			}
			start = end
		}
	}

	for _, line := range paragraphs {
		cand := line
		if buf.Len() > 0 {
			cand = buf.String() + "\n" + line
		}
		cTok, cSize := estimateInputBlockCost(extractionInputBlock{Block: b.Block, Page: b.Page, Text: cand})
		if cTok <= targetTokens && cSize <= targetBytes {
			if buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			buf.WriteString(line)
			continue
		}
		if buf.Len() > 0 {
			flush()
		}
		lineTok, lineSize := estimateInputBlockCost(extractionInputBlock{Block: b.Block, Page: b.Page, Text: line})
		if lineTok <= targetTokens && lineSize <= targetBytes {
			buf.WriteString(line)
		} else {
			appendRuneSlices(line)
		}
	}
	flush()

	if len(out) == 0 {
		return []extractionInputBlock{b}
	}
	return out
}

// partitionExtractionWindows groups parsed blocks into one or more LLM-sized
// windows, preferring page boundaries when a page fits in the budget and
// adding a small 1-block boundary overlap for multi-window runs.
func partitionExtractionWindows(blocks []entity.ParsedMarkdownBlock, budget extractionBudget) ([]extractionWindow, error) {
	if len(blocks) == 0 {
		return nil, errors.New("未找到可抽取的内容，请先解析文档")
	}

	type unit struct {
		block  extractionInputBlock
		tokens int
		bytes  int
	}

	var units []unit
	for i, b := range blocks {
		pieces := splitOversizedBlock(extractionInputBlock{
			Block: i + 1,
			Page:  b.Page,
			Text:  compactBlockForLLM(b.Markdown),
		}, budget)
		for _, p := range pieces {
			toks, size := estimateInputBlockCost(p)
			units = append(units, unit{block: p, tokens: toks, bytes: size})
		}
	}

	// Group contiguous units by page (when page > 0) so windows prefer breaking
	// cleanly at page boundaries whenever possible.
	type pageGroup struct {
		units  []unit
		tokens int
		bytes  int
	}
	var groups []pageGroup
	for _, u := range units {
		if u.block.Page > 0 && len(groups) > 0 && groups[len(groups)-1].units[0].block.Page == u.block.Page {
			last := &groups[len(groups)-1]
			last.units = append(last.units, u)
			last.tokens += u.tokens
			last.bytes += u.bytes
		} else {
			groups = append(groups, pageGroup{
				units:  []unit{u},
				tokens: u.tokens,
				bytes:  u.bytes,
			})
		}
	}

	var rawWindows [][]unit
	var cur []unit
	curTokens, curBytes := 0, 0

	flushWindow := func() {
		if len(cur) > 0 {
			rawWindows = append(rawWindows, cur)
			cur = nil
			curTokens = 0
			curBytes = 0
		}
	}

	appendUnit := func(u unit) {
		if len(cur) > 0 && (curTokens+u.tokens > budget.BlockTokens || curBytes+u.bytes > budget.BlockBytes) {
			flushWindow()
		}
		cur = append(cur, u)
		curTokens += u.tokens
		curBytes += u.bytes
	}

	for _, g := range groups {
		if len(cur) > 0 && (curTokens+g.tokens > budget.BlockTokens || curBytes+g.bytes > budget.BlockBytes) {
			flushWindow()
		}
		if g.tokens <= budget.BlockTokens && g.bytes <= budget.BlockBytes {
			cur = append(cur, g.units...)
			curTokens += g.tokens
			curBytes += g.bytes
			continue
		}
		// Page itself exceeds one window: pack block-by-block.
		for _, u := range g.units {
			appendUnit(u)
		}
	}
	flushWindow()

	if len(rawWindows) > maxExtractionWindows {
		return nil, fmt.Errorf("文档内容过长（需切分 %d 个分片，超出上限 %d），建议拆分文档后再抽取", len(rawWindows), maxExtractionWindows)
	}

	windows := make([]extractionWindow, 0, len(rawWindows))
	for i, rw := range rawWindows {
		winUnits := rw
		overlapBlock := 0
		// Add 1 trailing block of overlap from previous window when small enough
		// so values straddling a window boundary are still captured.
		if i > 0 && len(rawWindows[i-1]) > 0 {
			prevTail := rawWindows[i-1][len(rawWindows[i-1])-1]
			if prevTail.block.Block != rw[0].block.Block &&
				prevTail.tokens <= budget.BlockTokens/6 &&
				prevTail.bytes <= budget.BlockBytes/6 {
				totalTok, totalBytes := prevTail.tokens, prevTail.bytes
				for _, u := range rw {
					totalTok += u.tokens
					totalBytes += u.bytes
				}
				if totalTok <= budget.BlockTokens && totalBytes <= budget.BlockBytes {
					winUnits = append([]unit{prevTail}, rw...)
					overlapBlock = prevTail.block.Block
				}
			}
		}

		winBlocks := make([]extractionInputBlock, len(winUnits))
		startBlock, endBlock := 0, 0
		startPage, endPage := 0, 0
		for j, u := range winUnits {
			winBlocks[j] = u.block
			if startBlock == 0 || u.block.Block < startBlock {
				startBlock = u.block.Block
			}
			if u.block.Block > endBlock {
				endBlock = u.block.Block
			}
			if u.block.Page > 0 {
				if startPage == 0 || u.block.Page < startPage {
					startPage = u.block.Page
				}
				if u.block.Page > endPage {
					endPage = u.block.Page
				}
			}
		}

		windows = append(windows, extractionWindow{
			Index:        i + 1,
			OverlapBlock: overlapBlock,
			StartBlock:   startBlock,
			EndBlock:     endBlock,
			StartPage:    startPage,
			EndPage:      endPage,
			Blocks:       winBlocks,
		})
	}

	return windows, nil
}

type extractionLLMCaller func(ctx context.Context, systemInstruction, userPayload string) (string, error)

func runExtractionWindows(
	ctx context.Context,
	req ExtractionRequest,
	baseInstruction string,
	allBlocks []entity.ParsedMarkdownBlock,
	windows []extractionWindow,
	callModel extractionLLMCaller,
	onProgress func(ExtractionProgress),
) (*ExtractionResult, error) {
	emit := func(p ExtractionProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	reqForPayload := req
	reqForPayload.Stream = false
	total := len(windows)

	// Fast path: entire document fits in a single window.
	if total == 1 {
		w := windows[0]
		emit(ExtractionProgress{
			Stage:       "extracting",
			Message:     "正在抽取字段…",
			Completed:   0,
			Total:       1,
			StartPage:   w.StartPage,
			EndPage:     w.EndPage,
			StartBlock:  w.StartBlock,
			EndBlock:    w.EndBlock,
			TotalBlocks: len(allBlocks),
		})
		payload, _ := marshalJSONNoEscape(struct {
			ExtractionRequest
			Blocks []extractionInputBlock `json:"blocks"`
		}{reqForPayload, w.Blocks})
		answer, err := callModel(ctx, baseInstruction, string(payload))
		if err != nil {
			return nil, err
		}
		res, err := decodeExtraction(answer, reqForPayload, allBlocks)
		if err != nil {
			return nil, err
		}
		found := countFoundFields(res.Fields)
		common.Info(fmt.Sprintf("extraction single-window complete: blocks=%d payload_bytes=%d found=%d/%d", len(allBlocks), len(payload), found, len(res.Fields)))
		emit(ExtractionProgress{
			Stage:       "done",
			Message:     "抽取完成",
			Completed:   1,
			Total:       1,
			WindowIndex: 1,
			StartPage:   w.StartPage,
			EndPage:     w.EndPage,
			StartBlock:  w.StartBlock,
			EndBlock:    w.EndBlock,
			TotalBlocks: len(allBlocks),
			FoundFields: found,
		})
		return res, nil
	}

	// Map-Reduce path: execute windows concurrently with bounded workers.
	emit(ExtractionProgress{
		Stage:       "extracting",
		Message:     fmt.Sprintf("文档较长，已切分为 %d 个分片并行抽取（0 / %d）", total, total),
		Completed:   0,
		Total:       total,
		TotalBlocks: len(allBlocks),
	})

	mapCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	windowResults := make([]*ExtractionResult, total)
	jobs := make(chan extractionWindow, total)
	for _, w := range windows {
		jobs <- w
	}
	close(jobs)

	var (
		mu          sync.Mutex
		completed   int
		foundNames  = map[string]struct{}{}
		firstErr    error
		wg          sync.WaitGroup
		workerCount = min(extractionMapConcurrency, total)
	)

	for range workerCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for w := range jobs {
				if mapCtx.Err() != nil {
					return
				}
				winInstruction := fmt.Sprintf(
					"%s 当前为长文档第 %d/%d 个分片（块 %d-%d），仅抽取本分片中明确出现的信息；未在本分片出现的字段返回 null，禁止猜测或编造；block 必须填写输入块中给出的原始 block 编号。数组字段另返回与 value 逐项对应的 item_blocks 整数数组，注明每项的原始块编号，无法确定用 0。保留原文中重复的明细，勿自行去重。",
					baseInstruction, w.Index, total, w.StartBlock, w.EndBlock,
				)
				payload, _ := marshalJSONNoEscape(struct {
					ExtractionRequest
					Blocks []extractionInputBlock `json:"blocks"`
				}{reqForPayload, w.Blocks})

				answer, err := callModel(mapCtx, winInstruction, string(payload))
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					mu.Unlock()
					return
				}
				decoded, err := decodeExtraction(answer, reqForPayload, allBlocks)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("第 %d/%d 分片解析失败：%w", w.Index, total, err)
						cancel()
					}
					mu.Unlock()
					return
				}

				common.Info(fmt.Sprintf("extraction map window %d/%d complete: blocks=%d-%d payload_bytes=%d found=%d", w.Index, total, w.StartBlock, w.EndBlock, len(payload), countFoundFields(decoded.Fields)))

				mu.Lock()
				windowResults[w.Index-1] = decoded
				completed++
				for _, fv := range decoded.Fields {
					if fv.Value != nil {
						foundNames[fv.Name] = struct{}{}
					}
				}
				doneNow := completed
				foundNow := len(foundNames)
				mu.Unlock()

				emit(ExtractionProgress{
					Stage:       "extracting",
					Message:     fmt.Sprintf("正在并行抽取分片（已完成 %d / %d）", doneNow, total),
					Completed:   doneNow,
					Total:       total,
					WindowIndex: w.Index,
					StartPage:   w.StartPage,
					EndPage:     w.EndPage,
					StartBlock:  w.StartBlock,
					EndBlock:    w.EndBlock,
					TotalBlocks: len(allBlocks),
					FoundFields: foundNow,
				})
			}
		}()
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	emit(ExtractionProgress{
		Stage:       "merging",
		Message:     fmt.Sprintf("已完成 %d 个分片抽取，正在合并去重结果…", total),
		Completed:   total,
		Total:       total,
		TotalBlocks: len(allBlocks),
		FoundFields: len(foundNames),
	})

	removeOverlapCopies(windows, windowResults)
	merged := mergeExtractionResults(reqForPayload, windowResults)

	emit(ExtractionProgress{
		Stage:       "done",
		Message:     "抽取完成",
		Completed:   total,
		Total:       total,
		TotalBlocks: len(allBlocks),
		FoundFields: countFoundFields(merged.Fields),
	})

	return merged, nil
}

func countFoundFields(fields []extractedValue) int {
	n := 0
	for _, f := range fields {
		if f.Value != nil {
			n++
		}
	}
	return n
}

func mergeExtractionResults(req ExtractionRequest, parts []*ExtractionResult) *ExtractionResult {
	byName := map[string][]extractedValue{}
	var order []string
	seenOrder := map[string]bool{}

	for _, part := range parts {
		if part == nil {
			continue
		}
		for _, v := range part.Fields {
			if !seenOrder[v.Name] {
				seenOrder[v.Name] = true
				order = append(order, v.Name)
			}
			byName[v.Name] = append(byName[v.Name], v)
		}
	}

	out := &ExtractionResult{}
	if req.Mode == "fields" {
		out.Fields = make([]extractedValue, 0, len(req.Fields))
		for _, f := range req.Fields {
			out.Fields = append(out.Fields, mergeFieldValues(f, byName[f.Name], req.Explain))
		}
		return out
	}

	out.Fields = make([]extractedValue, 0, len(order))
	for _, name := range order {
		out.Fields = append(out.Fields, mergePromptValues(name, byName[name], req.Explain))
	}
	return out
}

func hasVerifiedEvidence(v extractedValue) bool {
	return v.Match == exactMatch && v.Source != nil && strings.TrimSpace(v.Quote) != ""
}

func mergeExplanations(candidates []extractedValue, enabled bool) string {
	if !enabled {
		return ""
	}
	var notes []string
	seen := map[string]bool{}
	for _, c := range candidates {
		exp := strings.TrimSpace(c.Explanation)
		if exp == "" || seen[exp] {
			continue
		}
		seen[exp] = true
		notes = append(notes, exp)
		if len(notes) >= 3 {
			break
		}
	}
	return strings.Join(notes, "；")
}

func canonicalValueKey(v any) string {
	switch val := v.(type) {
	case string:
		return "s:" + strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(val))), " ")
	default:
		raw, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprintf("v:%v", val)
		}
		return "j:" + string(raw)
	}
}

func pickBestEvidence(candidates []extractedValue) extractedValue {
	for _, c := range candidates {
		if hasVerifiedEvidence(c) {
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return extractedValue{}
}

// A window can repeat only the last unit of its predecessor. Match occurrences
// one-to-one in that unit, never deduplicate by value across the document.
func removeOverlapCopies(windows []extractionWindow, parts []*ExtractionResult) {
	for i := len(windows) - 1; i > 0; i-- {
		shared := windows[i].OverlapBlock
		if shared == 0 {
			continue
		}
		type key struct{ name, value string }
		counts := make(map[key]int)
		for _, v := range parts[i-1].Fields {
			rows, _ := v.Value.([]any)
			for j, row := range rows {
				if itemBlock(v, j, len(rows)) == shared {
					raw, _ := json.Marshal(row)
					counts[key{v.Name, string(raw)}]++
				}
			}
		}
		for j := range parts[i].Fields {
			v := &parts[i].Fields[j]
			rows, ok := v.Value.([]any)
			if !ok {
				continue
			}
			kept := make([]any, 0, len(rows))
			var refs []int
			var details []extractedValue
			for n, row := range rows {
				block := itemBlock(*v, n, len(rows))
				if block == shared {
					raw, _ := json.Marshal(row)
					k := key{v.Name, string(raw)}
					if counts[k] > 0 {
						counts[k]--
						continue
					}
				}
				kept = append(kept, row)
				if len(v.Details) == len(rows) {
					details = append(details, v.Details[n])
				}
				refs = append(refs, block)
			}
			v.Value = kept
			v.Details = details
			v.ItemBlocks = refs
		}
	}
}

func itemBlock(v extractedValue, index, size int) int {
	if len(v.ItemBlocks) == size {
		return v.ItemBlocks[index]
	}
	if size == 1 && v.Source != nil {
		return v.Block
	}
	return 0
}

func mergeArrayCandidates(name string, candidates []extractedValue, explain bool) extractedValue {
	var merged []any
	var details []extractedValue
	var refs []int
	var located bool
	var nonEmptyCandidates []extractedValue

	for _, c := range candidates {
		rows, ok := c.Value.([]any)
		if !ok || len(rows) == 0 {
			continue
		}
		nonEmptyCandidates = append(nonEmptyCandidates, c)
		for i, item := range rows {
			if item == nil {
				continue
			}
			block := itemBlock(c, i, len(rows))
			located = located || block > 0
			refs = append(refs, block)
			merged = append(merged, item)
			if len(c.Details) == len(rows) {
				details = append(details, c.Details[i])
			}
		}
	}

	if len(merged) == 0 {
		return extractedValue{Name: name, Value: nil}
	}
	if !located {
		refs = nil
	}
	primary := pickBestEvidence(nonEmptyCandidates)
	return extractedValue{
		Name:        name,
		Value:       merged,
		ItemBlocks:  refs,
		Block:       primary.Block,
		Quote:       primary.Quote,
		Source:      primary.Source,
		Match:       primary.Match,
		Details:     details,
		Explanation: mergeExplanations(nonEmptyCandidates, explain),
	}
}

func mergeObjectCandidates(name string, childNames []string, candidates []extractedValue, explain bool) extractedValue {
	type objCandidate struct {
		ev  extractedValue
		obj map[string]any
	}
	var valid []objCandidate
	var allKeys []string
	seenKey := map[string]bool{}
	for _, k := range childNames {
		if !seenKey[k] {
			seenKey[k] = true
			allKeys = append(allKeys, k)
		}
	}
	for _, c := range candidates {
		obj, ok := c.Value.(map[string]any)
		if !ok || len(obj) == 0 {
			continue
		}
		valid = append(valid, objCandidate{ev: c, obj: obj})
		if len(childNames) == 0 {
			for k := range obj {
				if !seenKey[k] {
					seenKey[k] = true
					allKeys = append(allKeys, k)
				}
			}
		}
	}
	if len(valid) == 0 {
		return extractedValue{Name: name, Value: nil}
	}

	merged := map[string]any{}
	var details []extractedValue
	hasAnyValue := false
	for _, k := range allKeys {
		var members []extractedValue
		for _, vc := range valid {
			if vc.obj[k] == nil {
				continue
			}
			member := extractedValue{Name: k, Value: vc.obj[k]}
			for _, d := range vc.ev.Details {
				if d.Name == k {
					member = d
					break
				}
			}
			members = append(members, member)
		}
		chosen := mergeScalarCandidates(k, members, explain)
		merged[k] = chosen.Value
		details = append(details, chosen)
		hasAnyValue = hasAnyValue || chosen.Value != nil
	}
	if !hasAnyValue {
		return extractedValue{Name: name, Value: nil}
	}

	// Pick primary evidence from the candidate with verified evidence that
	// contributed the highest number of non-null child fields.
	bestIdx := 0
	bestScore := -1
	var rawCandidates []extractedValue
	for i, vc := range valid {
		rawCandidates = append(rawCandidates, vc.ev)
		nonNull := 0
		for _, v := range vc.obj {
			if v != nil {
				nonNull++
			}
		}
		score := nonNull
		if hasVerifiedEvidence(vc.ev) {
			score += 1000
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	primary := valid[bestIdx].ev
	return extractedValue{
		Name:        name,
		Value:       merged,
		Block:       primary.Block,
		Quote:       primary.Quote,
		Source:      primary.Source,
		Match:       primary.Match,
		Details:     details,
		Explanation: mergeExplanations(rawCandidates, explain),
	}
}

func mergeScalarCandidates(name string, candidates []extractedValue, explain bool) extractedValue {
	var nonNull []extractedValue
	for _, c := range candidates {
		if c.Value != nil {
			nonNull = append(nonNull, c)
		}
	}
	if len(nonNull) == 0 {
		return extractedValue{Name: name, Value: nil}
	}

	// Prefer candidates with verified evidence whenever any exist.
	pool := nonNull
	var verified []extractedValue
	for _, c := range nonNull {
		if hasVerifiedEvidence(c) {
			verified = append(verified, c)
		}
	}
	if len(verified) > 0 {
		pool = verified
	}

	type group struct {
		key   string
		count int
		first extractedValue
	}
	var groups []group
	byKey := map[string]int{}
	for _, c := range pool {
		k := canonicalValueKey(c.Value)
		if idx, ok := byKey[k]; ok {
			groups[idx].count++
			// Prefer earlier block index within the same canonical value.
			if c.Block > 0 && (groups[idx].first.Block == 0 || c.Block < groups[idx].first.Block) {
				groups[idx].first = c
			}
		} else {
			byKey[k] = len(groups)
			groups = append(groups, group{key: k, count: 1, first: c})
		}
	}

	best := groups[0]
	for _, g := range groups[1:] {
		if g.count > best.count {
			best = g
			continue
		}
		if g.count == best.count {
			// If both are strings and one strictly contains the other, prefer
			// the more complete string (e.g. full company name over abbreviation).
			bs, bOK := best.first.Value.(string)
			gs, gOK := g.first.Value.(string)
			if bOK && gOK && len(gs) > len(bs) && strings.Contains(gs, bs) {
				best = g
			}
		}
	}

	winner := best.first
	winner.Candidates = distinctCandidates(nonNull)
	if !explain {
		winner.Explanation = ""
	}
	return winner
}

func mergeFieldValues(f ExtractionField, candidates []extractedValue, explain bool) extractedValue {
	switch f.Type {
	case "array":
		return mergeArrayCandidates(f.Name, candidates, explain)
	case "object":
		childNames := make([]string, 0, len(f.Children))
		for _, c := range f.Children {
			childNames = append(childNames, c.Name)
		}
		return mergeObjectCandidates(f.Name, childNames, candidates, explain)
	default:
		return mergeScalarCandidates(f.Name, candidates, explain)
	}
}

func mergePromptValues(name string, candidates []extractedValue, explain bool) extractedValue {
	hasArray, hasObject := false, false
	for _, c := range candidates {
		switch c.Value.(type) {
		case []any:
			hasArray = true
		case map[string]any:
			hasObject = true
		}
	}
	if hasArray {
		return mergeArrayCandidates(name, candidates, explain)
	}
	if hasObject {
		return mergeObjectCandidates(name, nil, candidates, explain)
	}
	return mergeScalarCandidates(name, candidates, explain)
}
