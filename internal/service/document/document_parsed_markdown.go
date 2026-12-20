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
	"fmt"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service"
	"ragflow/internal/storage"
)

// GetDocumentParsedMarkdown returns the persisted parser-stage Markdown
// artifact for docID after checking document read permission. When the document
// has not yet been parsed with Markdown persistence enabled, it returns
// Available: false with nil error.
func (s *DocumentService) GetDocumentParsedMarkdown(ctx context.Context, docID string) (*entity.ParsedMarkdownDocument, error) {
	doc, err := s.documentDAO.GetByID(ctx, dao.DB, docID)
	if err != nil || doc == nil {
		return nil, ErrPreviewDocumentNotFound
	}
	if service.CheckDocumentAccess(ctx, doc.ID, doc.KbID, permission.OperationRead) != nil {
		return nil, ErrPreviewDocumentNotFound
	}

	storageImpl := storage.GetStorageFactory().GetStorage()
	if storageImpl == nil {
		return nil, fmt.Errorf("storage not initialized")
	}

	key := entity.ParsedMarkdownObjectKey(doc.ID)
	if !storageImpl.ObjExist(ctx, doc.KbID, key) {
		return &entity.ParsedMarkdownDocument{Available: false}, nil
	}

	data, err := storageImpl.Get(ctx, doc.KbID, key)
	if err != nil {
		return nil, fmt.Errorf("read parsed markdown %s/%s: %w", doc.KbID, key, err)
	}
	if len(data) == 0 {
		return &entity.ParsedMarkdownDocument{Available: false}, nil
	}

	var parsed entity.ParsedMarkdownDocument
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("decode parsed markdown %s/%s: %w", doc.KbID, key, err)
	}
	parsed.Available = true
	return &parsed, nil
}

// removeParsedMarkdown performs best-effort cleanup of a document's persisted
// parsed-Markdown object when the document is removed.
func removeParsedMarkdown(ctx context.Context, kbID, docID string) {
	if kbID == "" || docID == "" {
		return
	}
	storageImpl := storage.GetStorageFactory().GetStorage()
	if storageImpl == nil {
		return
	}
	key := entity.ParsedMarkdownObjectKey(docID)
	if !storageImpl.ObjExist(ctx, kbID, key) {
		return
	}
	if err := removeObjectBestEffort(ctx, storageImpl, kbID, key); err != nil {
		common.Warn(fmt.Sprintf("removeParsedMarkdown: failed to remove %s/%s: %v", kbID, key, err))
	}
}
