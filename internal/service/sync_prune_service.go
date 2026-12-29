//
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
//

package service

import (
	"context"
	"errors"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service/file"
)

// ErrSyncDocumentDeleterNotConfigured reports a missing production delete service.
var ErrSyncDocumentDeleterNotConfigured = errors.New("sync document deleter is not configured")

// SyncDocumentDeleter removes documents through the owning business service.
type SyncDocumentDeleter interface {
	// DeleteDocument removes a document and dependent business state.
	DeleteDocument(ctx context.Context, docID string) error
}

// SyncPruneService owns stale document deletion for complete prune snapshots.
type SyncPruneService struct {
	deleter SyncDocumentDeleter
	store   DocumentStore
}

// NewSyncPruneService creates a prune service.
func NewSyncPruneService(deleter SyncDocumentDeleter, store DocumentStore) *SyncPruneService {
	if store == nil {
		store = NewGormDocumentStore()
	}
	return &SyncPruneService{deleter: deleter, store: store}
}

// DeleteStale removes documents missing from the complete source snapshot.
func (s *SyncPruneService) DeleteStale(ctx context.Context, taskContext SyncTaskContext, retain map[string]struct{}) (int64, error) {
	if taskContext.Connector.TargetFolderID != "" && taskContext.Task.KbID == "" {
		return s.pruneFolder(ctx, taskContext, retain)
	}
	sourceType := SourceType(taskContext.Connector.Source, taskContext.Connector.ID)
	existing, err := s.store.ListIDs(ctx, taskContext.Knowledgebase.ID, sourceType)
	if err != nil {
		return 0, err
	}
	var removed int64
	for docID := range existing {
		if _, ok := retain[docID]; ok {
			continue
		}
		if s.deleter == nil {
			return removed, ErrSyncDocumentDeleterNotConfigured
		}
		if err = s.deleter.DeleteDocument(ctx, docID); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// RetainDocumentIDs calculates PRUNE retain IDs using both legacy and new schemes.
func RetainDocumentIDs(kbID, connectorID string, sourceIDs []string) map[string]struct{} {
	retain := make(map[string]struct{}, len(sourceIDs)*2)
	for _, sourceID := range sourceIDs {
		AddRetainDocumentID(retain, kbID, connectorID, sourceID)
	}
	return retain
}

// AddRetainDocumentID adds both legacy and current document IDs for one source ID.
func AddRetainDocumentID(retain map[string]struct{}, kbID, connectorID, sourceID string) {
	retain[Hash128(connectorID+":"+sourceID)] = struct{}{}
	retain[Hash128(kbID+":"+connectorID+":"+sourceID)] = struct{}{}
}

// A manual association makes the file independent of the remote lifecycle.
func (s *SyncPruneService) pruneFolder(ctx context.Context, task SyncTaskContext, retain map[string]struct{}) (int64, error) {
	c := task.Connector
	remover, ok := s.deleter.(file.DocRemover)
	if !ok {
		return 0, ErrSyncDocumentDeleterNotConfigured
	}
	ctx = permission.WithIdentity(ctx, c.UserID, c.TenantID)
	db := dao.DB.WithContext(ctx)
	subtreeFolders := []string{c.TargetFolderID}
	seenFolders := map[string]struct{}{c.TargetFolderID: {}}
	frontier := []string{c.TargetFolderID}
	var ownedSubfolders []entity.File
	for len(frontier) > 0 {
		var children []entity.File
		if err := db.Model(&entity.File{}).
			Select("id", "parent_id", "connector_id").
			Where("tenant_id = ? AND parent_id IN ? AND type = ?", c.TenantID, frontier, "folder").
			Find(&children).Error; err != nil {
			return 0, err
		}
		var next []string
		for _, child := range children {
			if _, ok := seenFolders[child.ID]; ok {
				continue
			}
			seenFolders[child.ID] = struct{}{}
			subtreeFolders = append(subtreeFolders, child.ID)
			next = append(next, child.ID)
			if child.ConnectorID == c.ID {
				ownedSubfolders = append(ownedSubfolders, child)
			}
		}
		frontier = next
	}
	var ids []string
	if err := db.Model(&entity.File{}).Where("tenant_id = ? AND connector_id = ? AND parent_id IN ? AND type <> ?", c.TenantID, c.ID, subtreeFolders, "folder").Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	files := file.NewFileService(remover)
	var removed int64
	for _, id := range ids {
		if _, keep := retain[id]; keep {
			continue
		}
		var foreign int64
		if err := db.Table("file2document AS link").Joins("LEFT JOIN document AS d ON link.document_id = d.id").Joins("LEFT JOIN connector2kb AS dest ON dest.kb_id = d.kb_id AND dest.connector_id = ?", c.ID).Where("link.file_id = ? AND (dest.id IS NULL OR d.source_type IS NULL OR d.source_type <> ?)", id, SourceType(c.Source, c.ID)).Count(&foreign).Error; err != nil {
			return removed, err
		}
		if foreign > 0 {
			continue
		}
		var active int64
		if err := db.Model(&entity.SyncLogs{}).Where("id = ? AND connector_id = ? AND status = ?", task.Task.ID, c.ID, dao.SyncStatusRunning).Count(&active).Error; err != nil {
			return removed, err
		}
		if active == 0 {
			return removed, context.Canceled
		}
		if err := files.DeleteFiles(ctx, []string{id}); err != nil {
			return removed, err
		}
		removed++
	}
	// Clean up empty connector-owned subfolders bottom-up.
	for i := len(ownedSubfolders) - 1; i >= 0; i-- {
		sub := ownedSubfolders[i]
		var childCount int64
		if err := db.Model(&entity.File{}).Where("tenant_id = ? AND parent_id = ?", c.TenantID, sub.ID).Count(&childCount).Error; err != nil {
			return removed, err
		}
		if childCount == 0 {
			_ = files.DeleteFiles(ctx, []string{sub.ID})
		}
	}
	return removed, nil
}
