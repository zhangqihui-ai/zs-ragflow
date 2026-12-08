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

package service

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.uber.org/zap"

	"ragflow/internal/agentic_rag"
	"ragflow/internal/common"
	"ragflow/internal/engine"
	enginetypes "ragflow/internal/engine/types"
)

// Match bare citation runs at the end of a claim, leaving bracketed prose
// and Markdown links outside that position alone.
var bareCitationRun = regexp.MustCompile(`(?m)((?:[ \t]*\[[0-9]+\])+)([。！？；，、.!?;,]|[ \t]*$)`)
var bareCitation = regexp.MustCompile(`\[([0-9]+)\]`)
var externalCanonicalCitation = regexp.MustCompile(`\[ID:([0-9]+)\]`)
var bareCitationGroups = regexp.MustCompile(`(?m)((?:[ \t]*\[[ \t]*[0-9]+(?:[ \t]*[,，][ \t]*[0-9]+)+[ \t]*\])+)([ \t]*[。！？；，、.!?;,]|[ \t]*$)`)
var bareCitationNumber = regexp.MustCompile(`[0-9]+`)

func normalizeAgenticCitationGroups(answer string, evidenceCount int, quote bool) string {
	return rewriteCitationProse(answer, bareCitationGroups, func(match string) string {
		parts := bareCitationGroups.FindStringSubmatch(match)
		var markers strings.Builder
		seen := make(map[int]bool)
		looksLikeCitation := false
		for _, digits := range bareCitationNumber.FindAllString(parts[1], -1) {
			n, err := strconv.Atoi(digits)
			if err != nil || (len(digits) > 1 && digits[0] == '0') {
				continue
			}
			// Preserve ordinary lists of years and large numbers if none can
			// name a passage from this run.
			looksLikeCitation = looksLikeCitation || n < evidenceCount || len(digits) <= 3
			if quote && n < evidenceCount && !seen[n] {
				fmt.Fprintf(&markers, "[ID:%d]", n)
				seen[n] = true
			}
		}
		if !looksLikeCitation {
			return match
		}
		if markers.Len() == 0 {
			return parts[2]
		}
		space := parts[1][:len(parts[1])-len(strings.TrimLeft(parts[1], " \t"))]
		return space + markers.String() + parts[2]
	})
}

func stripAgenticBareCitations(answer string, evidenceCount int) string {
	if evidenceCount == 0 {
		return answer
	}
	return rewriteCitationProse(answer, bareCitationRun, func(run string) string {
		parts := bareCitationRun.FindStringSubmatch(run)
		markers := bareCitation.ReplaceAllStringFunc(parts[1], func(marker string) string {
			digits := marker[1 : len(marker)-1]
			number, err := strconv.Atoi(digits)
			if err == nil && (number <= evidenceCount || len(digits) <= 3) && (number == 0 || digits[0] != '0') {
				return ""
			}
			return marker
		})
		return strings.TrimRight(markers, " \t") + parts[2]
	})
}

func formatExternalAgenticCitations(answer string, reference map[string]interface{}) string {
	chunks, _ := reference["chunks"].([]map[string]interface{})
	return externalCanonicalCitation.ReplaceAllStringFunc(answer, func(marker string) string {
		digits := marker[len("[ID:") : len(marker)-1]
		index, err := strconv.Atoi(digits)
		if err != nil || index >= len(chunks) {
			return ""
		}
		return "[" + strconv.Itoa(index+1) + "]"
	})
}

// buildAgenticReference turns the answer's citations into the reference payload
// the naive pipeline ships, and rewrites the answer's markers to that payload's
// numbering. The answer cites the run's evidence handles ([ID:n], the numbering
// the model was shown); an answer that named passages by raw chunk_id instead
// (a document-level question has no handle to write) falls back to that path.
// Web passages resolve from the run's registry; only corpus ids reach the index.
// With no resolvable citations both come back unchanged: an empty reference
// keeps the SSE shape the UI expects, and the untouched text is the honest state
// of an answer whose sources could not be loaded.
func (s *ChatPipelineService) buildAgenticReference(ctx context.Context, tenantID string, datasetIDs []string, final string, registry *agentic_rag.EvidenceRegistry) (map[string]interface{}, string) {
	// Normalize the answer's markers BEFORE anything reads them. A reasoning
	// model parks the whole answer inside <think>, so the normalization covers
	// the entire text rather than a post-`</think>` tail: a handle sitting in
	// the thinking stretch is cited exactly like one in the visible prose.
	//
	normalized := agentic_rag.NormalizeCitationHandles(
		final, len(registry.IDs()))
	normalized = RepairBadCitationFormats(normalized)
	normalized = agentic_rag.NormalizeChunkCitations(normalized, registry)
	// A model may cite a web result with a Markdown link instead of its
	// handle. Only links to sources actually shown during this run qualify.
	linkedURLs := make(map[string]bool)
	for n, id := range registry.IDs() {
		web, ok := registry.WebResult(id)
		if !ok || linkedURLs[web.URL] {
			continue
		}
		linkedURLs[web.URL] = true
		marker := fmt.Sprintf("[ID:%d]", n)
		if !strings.Contains(normalized, marker) {
			linkEnd := "](" + web.URL + ")"
			normalized = strings.ReplaceAll(normalized, linkEnd, linkEnd+" "+marker)
		}
	}

	// Preferred: the answer's own [ID:n] handles, resolved against the run's
	// evidence registry — the same numbering the model was shown, so a marker
	// can only name a passage that actually reached the context.
	cited := agentic_rag.CitedIDsFromMarkers(normalized, registry)
	byHandles := len(cited) > 0
	if !byHandles {
		// Fallback: an answer that named passages by raw chunk_id. A
		// document-level question has no [ID:n] handle to write.
		cited = agentic_rag.ExtractCitedChunkIDs(normalized)
	} else {
		seen := make(map[string]bool, len(cited))
		for _, id := range cited {
			seen[id] = true
		}
		for _, id := range agentic_rag.ExtractCitedChunkIDs(normalized) {
			if !seen[id] {
				cited = append(cited, id)
				seen[id] = true
			}
		}
	}
	if len(cited) == 0 {
		logAgenticCitationBuild(ctx, registry, 0, 0, 0, false, len(normalized))
		return map[string]interface{}{}, normalized
	}
	// Keep only ids that actually resolved, preserving first-appearance
	// order: the marker number IS the chunk's position in the payload array.
	byID := make(map[string]map[string]interface{}, len(cited))
	var corpusIDs []string
	for _, id := range cited {
		if web, ok := registry.WebResult(id); ok {
			title := web.Title
			if title == "" {
				title = web.URL
			}
			byID[id] = map[string]interface{}{
				"id": id, "doc_id": web.URL, "docnm_kwd": title,
				"content_with_weight": web.Content, "url": web.URL,
				"kb_id": []interface{}{}, "img_id": "", "positions": []interface{}{},
			}
		} else {
			corpusIDs = append(corpusIDs, id)
		}
	}
	rows := fetchChunksByIDs(ctx, tenantID, datasetIDs, corpusIDs)
	for _, r := range rows {
		if id, ok := r["id"].(string); ok {
			byID[id] = r
		}
	}
	resolved := make([]string, 0, len(cited))
	for _, id := range cited {
		if _, ok := byID[id]; ok {
			resolved = append(resolved, id)
		}
	}
	if len(resolved) == 0 {
		logAgenticCitationBuild(ctx, registry, len(cited), 0, 0, byHandles, len(normalized))
		return map[string]interface{}{}, normalized
	}
	ordered := make([]map[string]interface{}, 0, len(resolved))
	for _, id := range resolved {
		ordered = append(ordered, byID[id])
	}
	marked := normalized
	if byHandles {
		// Compact the run-level handles ("[ID:265]") into the answer's own
		// first-citation order ("[ID:0]"), the numbering the payload ships.
		marked, _ = agentic_rag.ResolveCitations(normalized, registry, resolved)
	}
	marked = agentic_rag.InsertCitationMarkers(marked, resolved)
	marked, ordered = deduplicateAgenticCitations(marked, ordered)
	logAgenticCitationBuild(ctx, registry, len(cited), len(resolved), len(ordered), byHandles, len(marked))
	return map[string]interface{}{
		"chunks":   chunksFormat(ordered),
		"doc_aggs": agenticDocAggs(ordered),
	}, marked
}

func logAgenticCitationBuild(ctx context.Context, registry *agentic_rag.EvidenceRegistry, cited, resolved, published int, byHandle bool, answerBytes int) {
	common.InfoCtx(ctx, "agentic citations built",
		zap.String("request_id", externalChatRequestID(ctx)),
		zap.Int("evidence_count", len(registry.IDs())),
		zap.Int("cited", cited), zap.Int("resolved", resolved), zap.Int("published", published),
		zap.Bool("by_handle", byHandle), zap.Int("final_bytes", answerBytes))
}

// deduplicateAgenticCitations keeps one reference for identical text from
// copies of the same named file. The first cited copy supplies the preview.
func deduplicateAgenticCitations(answer string, chunks []map[string]interface{}) (string, []map[string]interface{}) {
	type passage struct {
		name string
		text string
	}
	firstPosition := make(map[passage]int)
	positions := make([]int, len(chunks))
	unique := make([]map[string]interface{}, 0, len(chunks))
	for i, chunk := range chunks {
		positions[i] = len(unique)
		name, _ := getChunkValue(chunk, "docnm_kwd", "document_name").(string)
		content, _ := getChunkValue(chunk, "content", "content_with_weight").(string)
		docID, _ := getChunkValue(chunk, "doc_id", "document_id").(string)
		imageID, _ := getChunkValue(chunk, "image_id", "img_id").(string)
		url, _ := chunk["url"].(string)
		if name != "" && strings.TrimSpace(content) != "" && docID != "" && imageID == "" && url == "" {
			key := passage{name: name, text: content}
			if position, ok := firstPosition[key]; ok {
				positions[i] = position
				continue
			}
			firstPosition[key] = len(unique)
		}
		unique = append(unique, chunk)
	}
	if len(unique) == len(chunks) {
		return answer, chunks
	}

	var out strings.Builder
	out.Grow(len(answer))
	seen := make(map[int]bool)
	end := 0
	for _, match := range CitationMarkerPattern.FindAllStringSubmatchIndex(answer, -1) {
		between := answer[end:match[0]]
		if strings.Trim(between, " \t") != "" {
			clear(seen)
		}
		digits := normalizeArabicDigits(answer[match[2]:match[3]])
		number, err := strconv.Atoi(digits)
		marker := answer[match[0]:match[1]]
		end = match[1]
		if err != nil || number >= len(positions) || (strings.HasPrefix(marker, "[ID:") && len(digits) > 1 && digits[0] == '0') {
			out.WriteString(between)
			out.WriteString(marker)
			clear(seen)
			continue
		}
		position := positions[number]
		if seen[position] {
			continue
		}
		seen[position] = true
		out.WriteString(between)
		fmt.Fprintf(&out, "[ID:%d]", position)
	}
	out.WriteString(answer[end:])
	return out.String(), unique
}

// fetchChunksByIDs loads the cited chunks from the tenant's index, keeping the
// engine row shape (chunk_id / content_with_weight / docnm_kwd / doc_id /
// kb_id / img_id / position_int) so chunksFormat can normalize it. The index is
// the chat's OWNING tenant's - the same scoping the agent's retrieval tools
// use.
func fetchChunksByIDs(ctx context.Context, tenantID string, datasetIDs, ids []string) []map[string]interface{} {
	de := engine.Get()
	if de == nil || len(ids) == 0 {
		return nil
	}
	req := &enginetypes.SearchRequest{
		IndexNames:   []string{fmt.Sprintf("ragflow_%s", tenantID)},
		KbIDs:        datasetIDs,
		Filter:       map[string]interface{}{"id": ids},
		SelectFields: []string{"content_with_weight", "docnm_kwd", "doc_id", "kb_id", "img_id", "position_int"},
		Limit:        len(ids),
	}
	res, err := de.Search(ctx, req)
	if err != nil {
		common.WarnCtx(ctx, "agentic citation chunk fetch failed", zap.Error(err))
		return nil
	}
	return res.Chunks
}

// agenticDocAggs aggregates the fetched chunks per document - the doc_aggs
// shape the UI's citation popover resolves documents from (doc_id + doc_name,
// plus a chunk count for parity with the naive payload).
func agenticDocAggs(chunks []map[string]interface{}) []interface{} {
	order := make([]string, 0, len(chunks))
	agg := make(map[string]map[string]interface{}, len(chunks))
	for _, ck := range chunks {
		docID, _ := ck["doc_id"].(string)
		if docID == "" {
			continue
		}
		if _, ok := agg[docID]; !ok {
			order = append(order, docID)
			agg[docID] = map[string]interface{}{
				"doc_id":   docID,
				"doc_name": ck["docnm_kwd"],
				"count":    0,
			}
			if url, _ := ck["url"].(string); url != "" {
				agg[docID]["url"] = url
			}
		}
		if n, ok := agg[docID]["count"].(int); ok {
			agg[docID]["count"] = n + 1
		}
	}
	out := make([]interface{}, 0, len(order))
	for _, docID := range order {
		out = append(out, agg[docID])
	}
	return out
}
