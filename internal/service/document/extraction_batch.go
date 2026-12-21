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
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

type ExtractionStore struct{ DB *gorm.DB }

var errStorage = errors.New("抽取数据读写失败")
var errAccess = errors.New("文档或知识库不存在，或没有读取权限")

func (req ExtractionRequest) snapshot() (json.RawMessage, error) {
	if req.Mode == "generate" {
		return nil, errors.New("请选择抽取模式")
	}
	if err := req.validate(); err != nil {
		return nil, err
	}
	return json.Marshal(req)
}

func (s ExtractionStore) Templates(ctx context.Context) ([]entity.ExtractionTemplate, error) {
	rows := []entity.ExtractionTemplate{}
	if s.DB.WithContext(ctx).Where("user_id = ?", permission.UserIDFromContext(ctx)).Order("name").Find(&rows).Error != nil {
		return nil, errStorage
	}
	return rows, nil
}

func (s ExtractionStore) SaveTemplate(ctx context.Context, name string, req ExtractionRequest) (*entity.ExtractionTemplate, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, errors.New("模板名称需为 1 至 100 个字符")
	}
	cfg, err := req.snapshot()
	if err != nil {
		return nil, err
	}
	row := entity.ExtractionTemplate{ID: common.GenerateUUID(), UserID: permission.UserIDFromContext(ctx), Name: name, Config: cfg}
	if s.DB.WithContext(ctx).Create(&row).Error != nil {
		return nil, errors.New("保存失败，请检查模板是否重名")
	}
	return &row, nil
}
func (s ExtractionStore) DeleteTemplate(ctx context.Context, id string) error {
	tx := s.DB.WithContext(ctx).Where("id = ? AND user_id = ?", id, permission.UserIDFromContext(ctx)).Delete(&entity.ExtractionTemplate{})
	if tx.Error != nil || tx.RowsAffected != 1 {
		return errors.New("删除失败，请刷新模板列表")
	}
	return nil
}

func (s ExtractionStore) check(ctx context.Context, kb string) error {
	return permission.NewDatabaseChecker(s.DB).CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: kb}, permission.OperationRead)
}

func (s ExtractionStore) CreateBatch(ctx context.Context, kb string, ids []string, req ExtractionRequest) (*entity.ExtractionBatch, error) {
	cfg, err := req.snapshot()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > 1000 {
		return nil, errors.New("每批请选择 1 至 1000 份文档")
	}
	if s.check(ctx, kb) != nil {
		return nil, errAccess
	}
	docs, err := dao.NewDocumentDAO().GetByIDs(ctx, s.DB, ids)
	if err != nil || len(docs) != len(ids) {
		return nil, errAccess
	}
	names := map[string]string{}
	for _, d := range docs {
		if d.KbID != kb {
			return nil, errAccess
		}
		names[d.ID] = d.ID
		if d.Name != nil {
			names[d.ID] = *d.Name
		}
	}
	dataset, err := dao.NewKnowledgebaseDAO().GetByID(ctx, s.DB, kb)
	if err != nil || dataset == nil {
		return nil, errAccess
	}
	batch := entity.ExtractionBatch{ID: common.GenerateUUID(), UserID: permission.UserIDFromContext(ctx), KbID: kb, TenantID: dataset.TenantID, WorkspaceID: permission.WorkspaceTeamFromContext(ctx), Config: cfg, Total: len(ids)}
	items := make([]entity.ExtractionItem, len(ids))
	for i, id := range ids {
		name, ok := names[id]
		if !ok {
			return nil, errAccess
		}
		items[i] = entity.ExtractionItem{ID: common.GenerateUUID(), BatchID: batch.ID, DocID: id, Name: name, Ordinal: i, Status: "queued"}
		delete(names, id)
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&batch).Error; err != nil {
			return err
		}
		return tx.CreateInBatches(&items, 80).Error
	})
	if err != nil {
		return nil, errStorage
	}
	return &batch, nil
}

type BatchSummary struct {
	entity.ExtractionBatch
	Done   int `json:"done"`
	Failed int `json:"failed"`
}

func (s ExtractionStore) History(ctx context.Context, kb string, page int) ([]BatchSummary, error) {
	if s.check(ctx, kb) != nil {
		return nil, errAccess
	}
	rows := []BatchSummary{}
	err := s.DB.WithContext(ctx).Table("extraction_batch AS b").
		Select("b.id,b.created_at,b.total,b.kb_id,SUM(CASE WHEN i.status IN ('done','failed','cancelled') THEN 1 ELSE 0 END) AS done,SUM(CASE WHEN i.status='failed' THEN 1 ELSE 0 END) AS failed").
		Joins("JOIN extraction_item AS i ON i.batch_id=b.id").
		Where("b.user_id = ? AND b.kb_id = ?", permission.UserIDFromContext(ctx), kb).
		Group("b.id,b.created_at,b.total,b.kb_id").Order("b.created_at DESC,b.id DESC").Limit(20).Offset((page - 1) * 20).Scan(&rows).Error
	if err != nil {
		return nil, errStorage
	}
	return rows, nil
}

type BatchDetail struct {
	entity.ExtractionBatch
	Items []entity.ExtractionItem `json:"items"`
}

func (s ExtractionStore) CancelPending(ctx context.Context, id string) error {
	var batch entity.ExtractionBatch
	db := s.DB.WithContext(ctx)
	if db.Where("id = ? AND user_id = ?", id, permission.UserIDFromContext(ctx)).Take(&batch).Error != nil || s.check(ctx, batch.KbID) != nil {
		return errAccess
	}
	if db.Model(&entity.ExtractionItem{}).Where("batch_id = ? AND status = ?", id, "queued").Update("status", "cancelled").Error != nil {
		return errStorage
	}
	return nil
}

func (s ExtractionStore) Batch(ctx context.Context, id string) (*BatchDetail, error) {
	var detail BatchDetail
	db := s.DB.WithContext(ctx)
	if db.Where("id = ? AND user_id = ?", id, permission.UserIDFromContext(ctx)).Take(&detail.ExtractionBatch).Error != nil || s.check(ctx, detail.KbID) != nil {
		return nil, errAccess
	}
	if db.Where("batch_id = ?", id).Order("ordinal").Find(&detail.Items).Error != nil {
		return nil, errStorage
	}
	return &detail, nil
}

// claim uses a conditional update so multiple API replicas can share the queue.
// An abandoned lease becomes eligible after the two-minute model deadline.
func (s ExtractionStore) claim(ctx context.Context, now time.Time) (*entity.ExtractionItem, error) {
	db := s.DB.WithContext(ctx)
	const pending = "status = 'queued' OR (status = 'running' AND lease < ?)"
	var item entity.ExtractionItem
	tx := db.Where(pending, now.Unix()).Order("batch_id,ordinal").Limit(1).Find(&item)
	if tx.Error != nil || tx.RowsAffected == 0 {
		return nil, tx.Error
	}
	item.Lease = now.Add(3 * time.Minute).Unix()
	tx = db.Model(&item).Where(pending, now.Unix()).Updates(map[string]any{"status": "running", "lease": item.Lease})
	if tx.Error != nil || tx.RowsAffected == 0 {
		return nil, tx.Error
	}
	item.Status = "running"
	return &item, nil
}

func (s ExtractionStore) execute(ctx context.Context, svc *DocumentService, item *entity.ExtractionItem) (result *ExtractionResult, runErr error) {
	defer func() {
		if recover() != nil {
			runErr = errors.New("处理文档时发生异常")
			common.Error("extraction worker", runErr)
		}
	}()
	var batch entity.ExtractionBatch
	var req ExtractionRequest
	if s.DB.WithContext(ctx).Where("id = ?", item.BatchID).Take(&batch).Error != nil || json.Unmarshal(batch.Config, &req) != nil {
		return nil, errStorage
	}
	ctx = permission.WithIdentity(ctx, batch.UserID, batch.TenantID)
	ctx = permission.WithWorkspaceTeam(ctx, batch.WorkspaceID)
	if s.check(ctx, batch.KbID) != nil {
		return nil, errAccess
	}
	doc, err := svc.documentDAO.GetByID(ctx, s.DB, item.DocID)
	if err != nil || doc == nil || doc.KbID != batch.KbID {
		return nil, errAccess
	}
	return svc.Extract(ctx, item.DocID, req)
}
func (s ExtractionStore) finish(ctx context.Context, item *entity.ExtractionItem, result *ExtractionResult, err error) error {
	item.Status = "done"
	if err != nil {
		item.Status = "failed"
		item.Error = err.Error()
	} else {
		item.Result, _ = json.Marshal(result)
	}
	return s.DB.WithContext(ctx).Model(item).Where("status = ? AND lease = ?", "running", item.Lease).Select("Status", "Error", "Result").Updates(item).Error
}

func (s ExtractionStore) Run(ctx context.Context, svc *DocumentService) {
	for ctx.Err() == nil {
		item, err := s.claim(ctx, time.Now())
		if err != nil {
			common.Error("claim extraction item", err)
		}
		if item == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		result, runErr := s.execute(ctx, svc, item)
		if ctx.Err() != nil {
			return
		}
		if err := s.finish(ctx, item, result, runErr); err != nil {
			common.Error("save extraction item", err)
		}
	}
}
