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

package agentic_rag

import (
	"context"
	"strings"
	"sync"
)

type retrievalProgressKey struct{}

// Tool invocations can run concurrently with each other and with the event
// consumer. Serialize their writes to the per-turn reasoning stream.
type retrievalProgress struct {
	mu       sync.Mutex
	onDelta  func(string, string)
	pending  strings.Builder
	released bool
}

func (p *retrievalProgress) emit(content, reasoning string) {
	if content == "" && reasoning == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.released && content == "" {
		p.pending.WriteString(reasoning)
		return
	}
	p.onDelta(content, reasoning)
}

func (p *retrievalProgress) release(status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.released {
		return
	}
	p.released = true
	if status != "" {
		p.onDelta("", "**"+status+"**\n\n")
	}
	if p.pending.Len() > 0 {
		p.onDelta("", p.pending.String())
		p.pending.Reset()
	}
}

func reportRetrievalStart(ctx context.Context, status string) {
	if progress, ok := ctx.Value(retrievalProgressKey{}).(*retrievalProgress); ok {
		progress.release(status)
	}
}
