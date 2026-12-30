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
	"encoding/json"
	"fmt"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	syncerconnector "ragflow/internal/syncer/connector"
	"strconv"
	"strings"
	"time"
)

const maxSyncLogDetailItems = 100

// SyncTaskContext contains the database rows needed to execute a task.
type SyncTaskContext = dao.SyncTaskContext

// SyncStats accumulates task-level document results.
type SyncStats struct {
	Added      int64
	Updated    int64
	Skipped    int64
	ErrorCount int64
	ErrorMsg   string
	Items      []entity.SyncLogItem
	Truncated  int
}

// Add merges another stats value.
func (s *SyncStats) Add(other SyncStats) {
	s.Added += other.Added
	s.Updated += other.Updated
	s.Skipped += other.Skipped
	s.ErrorCount += other.ErrorCount
	s.Truncated += other.Truncated
	for _, item := range other.Items {
		if len(s.Items) < maxSyncLogDetailItems {
			s.Items = append(s.Items, item)
		} else {
			s.Truncated++
		}
	}
	if other.ErrorMsg != "" {
		if s.ErrorMsg != "" {
			s.ErrorMsg += "\n"
		}
		s.ErrorMsg += other.ErrorMsg
	}
}

// AddResult merges one document result.
func (s *SyncStats) AddResult(result DocumentUpsertResult) {
	switch result.Action {
	case DocumentActionAdded:
		s.Added++
	case DocumentActionUpdated:
		s.Updated++
	case DocumentActionSkipped:
		s.Skipped++
	}
}

// RecordDocument records per-document details for sync_logs.sync_detail.
func (s *SyncStats) RecordDocument(doc syncerconnector.SourceDocument, result DocumentUpsertResult) {
	if len(s.Items) >= maxSyncLogDetailItems {
		s.Truncated++
		return
	}
	name := strings.TrimSpace(doc.SemanticIdentifier)
	if name == "" {
		name = strings.TrimSpace(doc.SourceID)
	}
	ext := strings.TrimSpace(doc.Extension)
	if ext != "" {
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if !strings.HasSuffix(strings.ToLower(name), strings.ToLower(ext)) {
			name += ext
		}
	}
	sizeBytes := doc.SizeBytes
	if sizeBytes == 0 && len(doc.Blob) > 0 {
		sizeBytes = int64(len(doc.Blob))
	}
	item := entity.SyncLogItem{
		Error:     result.Error,
		Targets:   result.Targets,
		Name:      name,
		Action:    result.Action,
		SizeBytes: sizeBytes,
	}
	if doc.Metadata != nil {
		item.Table = stringConfigValue(doc.Metadata["table"])
		item.Database = stringConfigValue(doc.Metadata["database"])
		item.Columns = stringConfigValue(doc.Metadata["columns"])
		if n, err := strconv.Atoi(strings.TrimSpace(stringConfigValue(doc.Metadata["row_count"]))); err == nil && n > 0 {
			item.RowCount = n
		}
		if n, err := strconv.Atoi(strings.TrimSpace(stringConfigValue(doc.Metadata["column_count"]))); err == nil && n > 0 {
			item.ColumnCount = n
		}
		if n, err := strconv.Atoi(strings.TrimSpace(stringConfigValue(doc.Metadata["part"]))); err == nil && n > 0 {
			item.Part = n
		}
	}
	s.Items = append(s.Items, item)
}

// EncodeDetailJSON serializes accumulated per-document sync details.
func (s SyncStats) EncodeDetailJSON() string {
	if s.Skipped == 0 && len(s.Items) == 0 && s.Truncated == 0 {
		return ""
	}
	raw, err := json.Marshal(entity.SyncLogDetail{
		Skipped:   s.Skipped,
		Truncated: s.Truncated,
		Items:     s.Items,
	})
	if err != nil {
		return ""
	}
	return string(raw)
}

// SyncTaskService contains sync task business updates.
type SyncTaskService struct {
	taskDAO *dao.SyncTaskDAO
}

// NewSyncTaskService creates a task service.
func NewSyncTaskService(taskDAO *dao.SyncTaskDAO) *SyncTaskService {
	return &SyncTaskService{taskDAO: taskDAO}
}

// Claim marks a scheduled task running if no other scanner claimed it first.
func (s *SyncTaskService) Claim(ctx context.Context, taskID string) (bool, error) {
	claimed, err := s.taskDAO.ClaimTask(ctx, taskID, time.Now().Local())
	if err != nil || !claimed {
		return claimed, err
	}

	taskContext, err := s.taskDAO.GetTaskContext(ctx, taskID)
	if err != nil {
		return true, err
	}

	return true, s.taskDAO.MarkConnectorRunning(ctx, taskContext.Connector.ID)
}

// CompleteSync commits a successful SYNC task and schedules the next one.
func (s *SyncTaskService) CompleteSync(ctx context.Context, taskContext SyncTaskContext, pollRangeEnd time.Time, stats SyncStats) (string, error) {
	changed := stats.Added + stats.Updated
	return s.taskDAO.CompleteSyncTask(ctx, taskContext, pollRangeEnd, stats.Added, changed, stats.ErrorCount, stats.ErrorMsg, stats.EncodeDetailJSON())
}

// CompletePrune commits a successful PRUNE task and schedules the next one.
func (s *SyncTaskService) CompletePrune(ctx context.Context, taskContext SyncTaskContext, removed int64) (string, error) {
	return s.taskDAO.CompletePruneTask(ctx, taskContext, removed)
}

// IsFromBeginning reports whether a task is a full sync.
func IsFromBeginning(value *string) bool {
	if value == nil {
		return false
	}
	return strings.TrimSpace(*value) == "1"
}

// SourceType returns document source_type.
func SourceType(source, connectorID string) string {
	return fmt.Sprintf("%s/%s", source, connectorID)
}
