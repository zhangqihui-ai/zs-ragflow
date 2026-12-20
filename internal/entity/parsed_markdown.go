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

package entity

// ParsedMarkdownBlock is one ordered structural block emitted by the Parser
// before chunking. It carries its rendered Markdown fragment and optional PDF
// source coordinates so the UI can highlight the corresponding region on the
// original document.
type ParsedMarkdownBlock struct {
	Index     int     `json:"index"`
	Type      string  `json:"type"`
	Layout    string  `json:"layout,omitempty"`
	Page      int     `json:"page,omitempty"`
	Positions [][]int `json:"positions,omitempty"`
	Markdown  string  `json:"markdown"`
}

// ParsedMarkdownDocument is the persisted parser-level Markdown artifact for a
// document. It represents the ordered output of the Parser stage prior to
// chunking (unaffected by chunk overlap, splitting, or manual chunk edits).
type ParsedMarkdownDocument struct {
	Available   bool                  `json:"available"`
	Version     int                   `json:"version,omitempty"`
	Markdown    string                `json:"markdown,omitempty"`
	Blocks      []ParsedMarkdownBlock `json:"blocks,omitempty"`
	PageCount   int                   `json:"page_count,omitempty"`
	CharCount   int                   `json:"char_count,omitempty"`
	GeneratedAt string                `json:"generated_at,omitempty"`
}

// ParsedMarkdownObjectKey returns the deterministic object-storage key for a
// document's persisted parsed-Markdown artifact inside the dataset bucket.
func ParsedMarkdownObjectKey(docID string) string {
	return docID + ".parsed.md.json"
}
