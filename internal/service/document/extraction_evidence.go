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
	"reflect"
	"slices"
	"sort"
	"strings"

	"ragflow/internal/entity"
)

const (
	exactMatch   = "exact"
	partialMatch = "partial"
	unverified   = "unverified"
)

// Only a literal excerpt is exact. For a normalized table match, show text
// derived from the document rather than echoing an untrusted model quote.
func matchedExcerpt(text, quote string) (string, string) {
	if quote == "" {
		return "", ""
	}
	if strings.Contains(text, quote) {
		return quote, exactMatch
	}
	if !quoteMatchesBlock(text, quote) {
		return "", ""
	}
	plain := strings.Join(strings.Fields(strings.ReplaceAll(htmlTagPattern.ReplaceAllString(text, " "), "|", " ")), " ")
	if strings.Contains(plain, quote) {
		return quote, partialMatch
	}
	for _, line := range strings.Split(text, "\n") {
		if quoteMatchesBlock(line, quote) {
			return strings.TrimSpace(line), partialMatch
		}
	}
	return "", ""
}

func verifyQuote(v *extractedValue, blocks []entity.ParsedMarkdownBlock, block int, quote string, compact bool) {
	v.Match = unverified
	if v.Value == nil {
		return
	}
	quote = strings.TrimSpace(quote)
	attach := func(i int, excerpt, match string) {
		b := blocks[i]
		if compact {
			b.Markdown = excerpt
		}
		v.Source = &b
		v.Block = i + 1
		v.Quote = excerpt
		v.Match = match
	}
	if block == 0 && quote == "" {
		// Keep the existing long verbatim value fallback, marked as inferred.
		if str, ok := v.Value.(string); ok && !compact {
			for _, part := range splitQuoteClauses(str) {
				for _, candidate := range []string{part, stripListPrefix(part)} {
					if len([]rune(normalizeForQuoteMatch(candidate))) < 12 {
						continue
					}
					for i, b := range blocks {
						if excerpt, _ := matchedExcerpt(b.Markdown, candidate); excerpt != "" {
							attach(i, excerpt, partialMatch)
							return
						}
					}
				}
			}
		}
		return
	}
	if block < 1 || block > len(blocks) || quote == "" {
		return
	}
	offsets := []int{0, 1, -1, 2, -2, 3, -3}
	if compact {
		offsets = offsets[:1]
	}
	for _, offset := range offsets {
		i := block - 1 + offset
		if i < 0 || i >= len(blocks) {
			continue
		}
		if excerpt, match := matchedExcerpt(blocks[i].Markdown, quote); excerpt != "" {
			attach(i, excerpt, match)
			return
		}
	}
	// A composite citation can support a fragment, never the entire claim.
	for _, part := range splitQuoteClauses(quote) {
		for _, offset := range offsets {
			i := block - 1 + offset
			if i < 0 || i >= len(blocks) {
				continue
			}
			if excerpt, _ := matchedExcerpt(blocks[i].Markdown, part); excerpt != "" {
				attach(i, excerpt, partialMatch)
				return
			}
		}
	}
}

func scalarValue(value any) bool {
	switch value.(type) {
	case string, float64, bool:
		return true
	}
	return false
}

// Build a fresh value: source coordinates, review state and confidence always
// come from the server. The model supplies only values and citation hints.
func decodeField(f ExtractionField, raw extractedValue, req ExtractionRequest, blocks []entity.ParsedMarkdownBlock) extractedValue {
	v := extractedValue{Name: f.Name, Value: raw.Value}
	if req.Mode == "fields" {
		v.Value = typedValue(f, raw.Value)
	}
	if req.Explain {
		v.Explanation = raw.Explanation
	}
	if req.Evidence && v.Value != nil {
		verifyQuote(&v, blocks, raw.Block, raw.Quote, false)
	}
	switch value := v.Value.(type) {
	case []any:
		rows, _ := raw.Value.([]any)
		// Coercion may discard invalid array entries. Carry their original
		// indices through so subsequent citations cannot shift by one row.
		if req.Mode == "fields" && len(rows) > len(value) {
			var refs []int
			var quotes []string
			for i, row := range rows {
				if typedValue(f.arrayItem(), row) == nil {
					continue
				}
				if len(raw.ItemBlocks) == len(rows) {
					refs = append(refs, raw.ItemBlocks[i])
				}
				if len(raw.ItemQuotes) == len(rows) {
					quotes = append(quotes, raw.ItemQuotes[i])
				}
			}
			raw.ItemBlocks, raw.ItemQuotes = refs, quotes
		}
		if len(raw.ItemBlocks) == len(value) {
			v.ItemBlocks = append([]int(nil), raw.ItemBlocks...)
			for i, n := range v.ItemBlocks {
				if n < 1 || n > len(blocks) {
					v.ItemBlocks[i] = 0
				}
			}
		}
		if !req.Evidence {
			return v
		}
		for i, row := range value {
			d := extractedValue{Value: row}
			n := itemBlock(v, i, len(value))
			var q string
			if len(raw.ItemQuotes) == len(value) {
				q = raw.ItemQuotes[i]
			}
			if len(value) == 1 && q == "" {
				q = v.Quote
			}
			if q == "" {
				inferItemEvidence(&d, blocks, n)
			} else {
				verifyQuote(&d, blocks, n, q, true)
			}
			v.Details = append(v.Details, d)
		}
	case map[string]any:
		hints := map[string]extractedValue{}
		for _, hint := range raw.Details {
			hints[hint.Name] = hint
		}
		var keys []string
		for k := range value {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			hint := hints[k]
			d := extractedValue{Name: k, Value: value[k]}
			if req.Evidence && d.Value != nil {
				if hint.Block == 0 && v.Source != nil {
					hint.Block = v.Block
				}
				if hint.Quote == "" {
					inferItemEvidence(&d, blocks, hint.Block)
				} else {
					verifyQuote(&d, blocks, hint.Block, hint.Quote, true)
				}
			}
			if len(hint.Candidates) > 0 && scalarValue(d.Value) {
				child := ExtractionField{Name: k}
				for _, c := range f.Children {
					if c.Name == k {
						child = c
						break
					}
				}
				d = withAlternatives(d, child, hint.Candidates, req, blocks)
			}
			v.Details = append(v.Details, d)
		}
	default:
		if len(raw.Candidates) > 0 && (scalarValue(v.Value) || v.Value == nil) {
			v = withAlternatives(v, f, raw.Candidates, req, blocks)
		}
	}
	return v
}

func withAlternatives(v extractedValue, f ExtractionField, alternatives []extractedValue, req ExtractionRequest, blocks []entity.ParsedMarkdownBlock) extractedValue {
	choices := []extractedValue{v}
	for _, alt := range alternatives {
		if !scalarValue(alt.Value) {
			continue
		}
		candidate := extractedValue{Name: f.Name, Value: alt.Value}
		if req.Mode == "fields" {
			candidate.Value = typedValue(f, alt.Value)
		}
		if !scalarValue(candidate.Value) {
			continue
		}
		if req.Evidence {
			verifyQuote(&candidate, blocks, alt.Block, alt.Quote, true)
		}
		choices = append(choices, candidate)
	}

	return mergeScalarCandidates(f.Name, choices, req.Explain)
}

// A matching value with no literal model citation is a hint, not exact proof.
func inferItemEvidence(d *extractedValue, blocks []entity.ParsedMarkdownBlock, n int) {
	d.Match = unverified
	if !scalarValue(d.Value) || n < 1 || n > len(blocks) {
		return
	}
	text := scalarText(d.Value)
	if len([]rune(text)) < 2 {
		return
	}
	verifyQuote(d, blocks, n, text, true)
	if d.Source != nil {
		d.Match = partialMatch
	}
}

func scalarText(v any) string {
	if text, ok := v.(string); ok {
		return text
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Keep all distinct alternatives for review, including those excluded from
// automatic ranking. A repeated value contributes pages rather than conflicts.
func distinctCandidates(values []extractedValue) []extractedValue {
	var out []extractedValue
	byKey := map[string]int{}
	for _, v := range values {
		list := v.Candidates
		if len(list) == 0 {
			list = []extractedValue{v}
		}
		for _, c := range list {
			key := canonicalValueKey(c.Value)
			i, ok := byKey[key]
			if !ok {
				i = len(out)
				byKey[key] = i
				out = append(out, c)
			}
			pages := out[i].Pages
			if c.Source != nil && c.Source.Page > 0 && !slices.Contains(pages, c.Source.Page) {
				pages = append(pages, c.Source.Page)
			}
			if hasVerifiedEvidence(c) && !hasVerifiedEvidence(out[i]) || out[i].Source == nil && c.Source != nil {
				out[i] = c
			}
			out[i].Pages = pages
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

func applyScalarReview(field *extractedValue, value any, resolved bool) {
	changed := !reflect.DeepEqual(field.Value, value)
	if !changed && !resolved {
		return
	}
	if changed {
		field.Edited = true
		field.Value = value
		if field.Source != nil {
			field.Match = unverified
		}
	}
	if len(field.Candidates) > 1 {
		field.Resolved = true
		for _, choice := range field.Candidates {
			if reflect.DeepEqual(choice.Value, value) {
				field.Block, field.Source, field.Quote, field.Match = choice.Block, choice.Source, choice.Quote, choice.Match
				field.Explanation = choice.Explanation
				break
			}
		}
	}
}

func applyFieldReview(field *extractedValue, submitted extractedValue) {
	old := field.Value
	applyScalarReview(field, submitted.Value, submitted.Resolved)
	switch value := submitted.Value.(type) {
	case []any:
		if reflect.DeepEqual(old, value) {
			return
		}
		field.ItemBlocks = nil
		details := make([]extractedValue, len(value))
		for i, row := range value {
			if i < len(field.Details) && reflect.DeepEqual(field.Details[i].Value, row) {
				details[i] = field.Details[i]
			} else {
				details[i] = extractedValue{Value: row, Match: unverified}
			}
		}
		field.Details = details
	case map[string]any:
		resolved := map[string]bool{}
		for _, d := range submitted.Details {
			resolved[d.Name] = d.Resolved
		}
		for i := range field.Details {
			d := &field.Details[i]
			applyScalarReview(d, value[d.Name], resolved[d.Name])
		}
	case nil:
		field.ItemBlocks = nil
		field.Details = nil
	}
}

func unresolvedConflict(field extractedValue) bool {
	if len(field.Candidates) > 1 && !field.Resolved {
		return true
	}
	for _, d := range field.Details {
		if len(d.Candidates) > 1 && !d.Resolved {
			return true
		}
	}
	return false
}
