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
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

const (
	defaultExtractionWorkers = 4
	maxExtractionWorkers     = 16
	defaultPollMinInterval   = 2 * time.Second
	defaultPollMaxInterval   = 10 * time.Second
	claimMaxRetries          = 5
	extractionLease          = 3 * time.Minute
)

var extractionWakeup = make(chan struct{}, 1)

type ExtractionStore struct {
	DB      *gorm.DB
	Workers int

	heartbeatInterval time.Duration
	pollMin           time.Duration
	pollMax           time.Duration
	wakeup            chan struct{}
	runItem           func(context.Context, *entity.ExtractionItem) (*ExtractionResult, error)
}

func extractionWorkerCount(configured int) int {
	n := configured
	if n <= 0 {
		if raw := strings.TrimSpace(os.Getenv("EXTRACTION_BATCH_CONCURRENCY")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				n = parsed
			}
		}
	}
	if n <= 0 {
		n = defaultExtractionWorkers
	}
	if n > maxExtractionWorkers {
		return maxExtractionWorkers
	}
	return n
}

func (s ExtractionStore) pollIntervals() (time.Duration, time.Duration) {
	minDelay := s.pollMin
	if minDelay <= 0 {
		minDelay = defaultPollMinInterval
	}
	maxDelay := s.pollMax
	if maxDelay < minDelay {
		maxDelay = defaultPollMaxInterval
		if maxDelay < minDelay {
			maxDelay = minDelay
		}
	}
	return minDelay, maxDelay
}

func (s ExtractionStore) wakeupChan() chan struct{} {
	if s.wakeup != nil {
		return s.wakeup
	}
	return extractionWakeup
}

func (s ExtractionStore) notifyWakeup() {
	ch := s.wakeupChan()
	select {
	case ch <- struct{}{}:
	default:
	}
}

var errStorage = errors.New("抽取数据读写失败")
var errAccess = errors.New("文档或知识库不存在，或没有读取权限")

func (req ExtractionRequest) snapshot() (json.RawMessage, error) {
	if req.Mode == "generate" || req.Mode == "suggest" {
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
func (s ExtractionStore) UpdateTemplate(ctx context.Context, id, name string, req ExtractionRequest) (*entity.ExtractionTemplate, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id == "" {
		return nil, errors.New("模板不存在")
	}
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, errors.New("模板名称需为 1 至 100 个字符")
	}
	cfg, err := req.snapshot()
	if err != nil {
		return nil, err
	}
	userID := permission.UserIDFromContext(ctx)
	var existing entity.ExtractionTemplate
	if s.DB.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Take(&existing).Error != nil {
		return nil, errors.New("模板不存在或无权限修改")
	}
	tx := s.DB.WithContext(ctx).Model(&entity.ExtractionTemplate{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{"name": name, "config": cfg})
	if tx.Error != nil {
		return nil, errors.New("更新失败，请检查模板是否重名")
	}
	existing.Name = name
	existing.Config = cfg
	return &existing, nil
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
	s.notifyWakeup()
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
// Workers renew active leases until processing stops.
// Retries immediately on CAS contention so concurrent replicas don't sleep while
// additional queued items are available.
func (s ExtractionStore) claim(ctx context.Context, now time.Time) (*entity.ExtractionItem, error) {
	db := s.DB.WithContext(ctx)
	const pending = "status = 'queued' OR (status = 'running' AND lease < ?)"
	for attempt := 0; attempt < claimMaxRetries; attempt++ {
		var item entity.ExtractionItem
		tx := db.Where(pending, now.Unix()).Order("batch_id,ordinal").Limit(1).Find(&item)
		if tx.Error != nil || tx.RowsAffected == 0 {
			return nil, tx.Error
		}
		item.Lease = now.Add(extractionLease).Unix()
		tx = db.Model(&item).Where(pending, now.Unix()).Updates(map[string]any{"status": "running", "lease": item.Lease})
		if tx.Error != nil {
			return nil, tx.Error
		}
		if tx.RowsAffected > 0 {
			item.Status = "running"
			return &item, nil
		}
	}
	return nil, nil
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
	return svc.extract(ctx, item.DocID, req, false)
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

// Keep the lease token private to the heartbeat until the worker has stopped.
// Both renewal and completion compare the last token so neither can take over
// work reclaimed by a different process.
func (s ExtractionStore) renewLease(ctx context.Context, id string, token int64, now time.Time) (int64, error) {
	next := now.Add(extractionLease).Unix()
	if next <= token {
		return token, nil
	}
	tx := s.DB.WithContext(ctx).Model(&entity.ExtractionItem{}).
		Where("id = ? AND status = ? AND lease = ? AND lease >= ?", id, "running", token, now.Unix()).
		Update("lease", next)
	if tx.Error != nil {
		return token, tx.Error
	}
	if tx.RowsAffected == 0 {
		return 0, nil
	}
	return next, nil
}

func (s ExtractionStore) processItem(ctx context.Context, svc *DocumentService, item *entity.ExtractionItem) {
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	interval := s.heartbeatInterval
	if interval <= 0 {
		interval = extractionLease / 3
	}
	stop := make(chan struct{})
	done := make(chan int64, 1)
	go func(id string, token int64) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer func() { done <- token }()
		for {
			select {
			case <-workCtx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				now := time.Now()
				renewCtx, finish := context.WithTimeout(workCtx, interval/2)
				next, err := s.renewLease(renewCtx, id, token, now)
				finish()
				if err != nil {
					common.Error("renew extraction lease", err)
					if time.Now().Add(interval).Unix() < token {
						continue
					}
					next = 0
				}
				token = next
				if token == 0 {
					cancel()
					return
				}
			}
		}
	}(item.ID, item.Lease)
	var (
		result *ExtractionResult
		runErr error
	)
	if s.runItem != nil {
		result, runErr = s.runItem(workCtx, item)
	} else {
		result, runErr = s.execute(workCtx, svc, item)
	}
	close(stop)
	item.Lease = <-done
	if ctx.Err() != nil || item.Lease == 0 {
		return
	}
	if err := s.finish(ctx, item, result, runErr); err != nil {
		common.Error("save extraction item", err)
	}
}

func waitForExtractionWork(ctx context.Context, wakeup <-chan struct{}, delay time.Duration) (woken bool, ok bool) {
	timer := time.NewTimer(delay)
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()
	select {
	case <-ctx.Done():
		return false, false
	case <-wakeup:
		return true, true
	case <-timer.C:
		return false, true
	}
}

// Run dispatches queued batch extraction items across a bounded worker pool.
// New batches wake the dispatcher immediately via wakeup channel; idle polling
// backs off from 2s to 10s to minimize database load.
func (s ExtractionStore) Run(ctx context.Context, svc *DocumentService) {
	workers := extractionWorkerCount(s.Workers)
	minDelay, maxDelay := s.pollIntervals()
	wakeup := s.wakeupChan()

	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	defer wg.Wait()

	idleDelay := minDelay
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case sem <- struct{}{}:
		}

		item, err := s.claim(ctx, time.Now())
		if err != nil {
			common.Error("claim extraction item", err)
		}
		if item == nil {
			<-sem
			woken, ok := waitForExtractionWork(ctx, wakeup, idleDelay)
			if !ok {
				return
			}
			if woken {
				idleDelay = minDelay
			} else {
				idleDelay *= 2
				if idleDelay > maxDelay {
					idleDelay = maxDelay
				}
			}
			continue
		}

		idleDelay = minDelay
		wg.Add(1)
		go func(claimed *entity.ExtractionItem) {
			defer wg.Done()
			defer func() { <-sem }()
			s.processItem(ctx, svc, claimed)
		}(item)
	}
}

func normalizeReviewStatus(status string) (string, error) {
	switch strings.TrimSpace(status) {
	case "", "待校对":
		return "待校对", nil
	case "已确认":
		return "已确认", nil
	case "已拒绝":
		return "已拒绝", nil
	default:
		return "", errors.New("校对状态无效")
	}
}

func (s ExtractionStore) GetDocumentExtraction(ctx context.Context, docID string) (*entity.DocumentExtraction, error) {
	userID := permission.UserIDFromContext(ctx)
	if docID == "" || userID == "" {
		return nil, nil
	}
	var row entity.DocumentExtraction
	err := s.DB.WithContext(ctx).Where("doc_id = ? AND user_id = ?", docID, userID).Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, errStorage
	}
	return &row, nil
}

func (s ExtractionStore) SaveDocumentExtraction(
	ctx context.Context,
	docID, kbID, templateID, reviewStatus string,
	req ExtractionRequest,
	result *ExtractionResult,
) (*entity.DocumentExtraction, error) {
	userID := permission.UserIDFromContext(ctx)
	if docID == "" || userID == "" {
		return nil, errAccess
	}
	status, err := normalizeReviewStatus(reviewStatus)
	if err != nil {
		return nil, err
	}
	cfg, err := req.snapshot()
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("抽取结果不能为空")
	}
	result.Revision = common.GenerateUUID()
	rawResult, err := json.Marshal(result)
	if err != nil {
		return nil, errStorage
	}
	now := time.Now().UTC()
	row := entity.DocumentExtraction{
		ID:           common.GenerateUUID(),
		DocID:        docID,
		UserID:       userID,
		KbID:         kbID,
		TemplateID:   strings.TrimSpace(templateID),
		ReviewStatus: status,
		Config:       cfg,
		Result:       rawResult,
		UpdatedAt:    now,
	}
	err = s.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "doc_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"kb_id", "template_id", "review_status", "config", "result", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return nil, errStorage
	}
	return s.GetDocumentExtraction(ctx, docID)
}

func removeDocumentExtraction(ctx context.Context, docID string) {
	if docID == "" || dao.DB == nil {
		return
	}
	if err := dao.DB.WithContext(ctx).Where("doc_id = ?", docID).Delete(&entity.DocumentExtraction{}).Error; err != nil {
		common.Warn("removeDocumentExtraction failed for " + docID + ": " + err.Error())
	}
	if err := dao.DB.WithContext(ctx).Model(&entity.ExtractionItem{}).
		Where("doc_id = ? AND status = ?", docID, "queued").
		Update("status", "cancelled").Error; err != nil {
		common.Warn("cancel queued extraction items failed for " + docID + ": " + err.Error())
	}
}

// saveReview keeps the extraction-time configuration and evidence. A revision
// belongs to exactly one saved snapshot, including across tabs and reruns.
func (s ExtractionStore) saveReview(ctx context.Context, docID, review string, submitted ExtractionResult) (*entity.DocumentExtraction, error) {
	status, err := normalizeReviewStatus(review)
	if err != nil {
		return nil, err
	}
	userID := permission.UserIDFromContext(ctx)
	if userID == "" || docID == "" {
		return nil, errAccess
	}
	var row entity.DocumentExtraction
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("doc_id = ? AND user_id = ?", docID, userID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("未找到抽取结果，请刷新页面")
			}
			return errStorage
		}
		var saved ExtractionResult
		if json.Unmarshal(row.Result, &saved) != nil {
			return errStorage
		}
		if submitted.Revision != saved.Revision || len(submitted.Fields) != len(saved.Fields) {
			return errors.New("抽取结果已更新，请刷新后重新校对")
		}
		for i, v := range submitted.Fields {
			field := &saved.Fields[i]
			if v.Name != field.Name {
				return errors.New("抽取字段已变更，请刷新后重新校对")
			}
			applyFieldReview(field, v)
			if status == "已确认" && unresolvedConflict(*field) {
				return errors.New("请先核对存在冲突的字段")
			}
		}
		saved.Revision = common.GenerateUUID()
		raw, err := json.Marshal(saved)
		if err != nil {
			return errStorage
		}
		row.Result = raw
		row.ReviewStatus = status
		row.UpdatedAt = time.Now().UTC()
		if err := tx.Model(&row).Select("ReviewStatus", "Result", "UpdatedAt").Updates(&row).Error; err != nil {
			return errStorage
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &row, nil
}
