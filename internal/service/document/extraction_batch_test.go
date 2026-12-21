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
	"ragflow/internal/entity"
	"sync/atomic"
	"testing"
	"time"
)

func TestExtractionPersistence(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.ExtractionTemplate{}, &entity.ExtractionBatch{}, &entity.ExtractionItem{}, &entity.DocumentExtraction{}); err != nil {
		t.Fatal(err)
	}
	insertUserTenantForAccessCheck(t, "user-1", "tenant-1")
	insertTestKB(t, "kb", "tenant-1", 0, 0, 0)
	insertTestKB(t, "other", "tenant-1", 0, 0, 0)
	insertTestDoc(t, "a", "kb", 0, 0)
	insertTestDoc(t, "b", "kb", 0, 0)
	insertTestDoc(t, "c", "other", 0, 0)
	ctx := documentTestContext(t.Context())
	stranger := documentTestActorContext(ctx, "user-2", "tenant-1")
	store := ExtractionStore{DB: db}
	cfg := ExtractionRequest{Mode: "prompt", Prompt: "抽取编号", Evidence: true}
	tpl, err := store.SaveTemplate(ctx, "合同", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SaveTemplate(ctx, "合同", cfg); err == nil {
		t.Fatal("duplicate template")
	}
	if rows, err := store.Templates(stranger); err != nil || len(rows) != 0 {
		t.Fatal("template leaked")
	}
	if store.DeleteTemplate(stranger, tpl.ID) == nil {
		t.Fatal("unauthorized delete")
	}
	if _, err = store.UpdateTemplate(stranger, tpl.ID, "合同", cfg); err == nil {
		t.Fatal("unauthorized update")
	}
	updatedCfg := ExtractionRequest{Mode: "prompt", Prompt: "抽取合同编号与金额", Evidence: true}
	updatedTpl, err := store.UpdateTemplate(ctx, tpl.ID, "合同-修订", updatedCfg)
	if err != nil || updatedTpl.Name != "合同-修订" {
		t.Fatalf("update template failed: %#v %v", updatedTpl, err)
	}
	if _, err = store.UpdateTemplate(ctx, tpl.ID, "合同", cfg); err != nil {
		t.Fatalf("restore template failed: %v", err)
	}
	if rows, err := store.Templates(documentTestActorContext(ctx, "user-1", "tenant-2")); err != nil || len(rows) != 1 || string(rows[0].Config) != string(tpl.Config) {
		t.Fatalf("cross workspace load %v %v", rows, err)
	}
	if _, err = store.CreateBatch(ctx, "kb", []string{"a", "c"}, cfg); err == nil {
		t.Fatal("accepted foreign document")
	}
	batch, err := store.CreateBatch(ctx, "kb", []string{"a", "b"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteTemplate(ctx, tpl.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Batch(stranger, batch.ID); err == nil {
		t.Fatal("batch leaked")
	}
	now := time.Now()
	first, err := store.claim(ctx, now)
	if err != nil || first == nil || first.DocID != "a" {
		t.Fatalf("claim %v %v", first, err)
	}
	second, err := store.claim(ctx, now)
	if err != nil || second == nil || second.DocID != "b" {
		t.Fatalf("claim %v %v", second, err)
	}
	if err = store.finish(ctx, second, nil, errors.New("failed")); err != nil {
		t.Fatal(err)
	}
	if item, err := store.claim(ctx, now); err != nil || item != nil {
		t.Fatal("duplicate claim")
	}
	recovered, err := store.claim(ctx, now.Add(4*time.Minute))
	if err != nil || recovered == nil || recovered.ID != first.ID {
		t.Fatal("lost job")
	}
	if err = store.finish(ctx, first, nil, errors.New("stale")); err != nil {
		t.Fatal(err)
	}
	if err = store.finish(ctx, recovered, &ExtractionResult{Fields: []extractedValue{{Name: "编号", Value: "001"}}}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := store.History(ctx, "kb", 1)
	if err != nil || len(rows) != 1 || rows[0].Done != 2 || rows[0].Failed != 1 {
		t.Fatalf("history %#v %v", rows, err)
	}
	detail, err := store.Batch(ctx, batch.ID)
	if err != nil || len(detail.Items) != 2 || string(detail.Config) != string(tpl.Config) {
		t.Fatalf("detail %#v %v", detail, err)
	}
	var out ExtractionResult
	if json.Unmarshal(detail.Items[0].Result, &out) != nil || out.Fields[0].Value != "001" || detail.Items[1].Error != "failed" {
		t.Fatalf("bad output %#v", detail.Items)
	}

	next, err := store.CreateBatch(ctx, "kb", []string{"a"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if store.CancelPending(stranger, next.ID) == nil {
		t.Fatal("unauthorized cancellation")
	}
	if err := store.CancelPending(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if item, err := store.claim(ctx, now); err != nil || item != nil {
		t.Fatal("claimed cancelled document")
	}

	// Single-document extraction result & review persistence (upsert + isolation).
	saved, err := store.SaveDocumentExtraction(ctx, "a", "kb", "", "待校对", cfg, &ExtractionResult{
		Model:  "deepseek",
		Fields: []extractedValue{{Name: "编号", Value: "001"}},
	})
	if err != nil || saved == nil || saved.ReviewStatus != "待校对" {
		t.Fatalf("save document extraction: %#v %v", saved, err)
	}
	if other, err := store.GetDocumentExtraction(stranger, "a"); err != nil || other != nil {
		t.Fatalf("document extraction leaked across users: %#v %v", other, err)
	}
	updated, err := store.SaveDocumentExtraction(ctx, "a", "kb", "", "已确认", cfg, &ExtractionResult{
		Model:  "deepseek",
		Fields: []extractedValue{{Name: "编号", Value: "002", Edited: true}},
	})
	if err != nil || updated == nil || updated.ReviewStatus != "已确认" {
		t.Fatalf("upsert document extraction: %#v %v", updated, err)
	}
	var persisted ExtractionResult
	if json.Unmarshal(updated.Result, &persisted) != nil || len(persisted.Fields) != 1 || persisted.Fields[0].Value != "002" || !persisted.Fields[0].Edited {
		t.Fatalf("unexpected persisted result: %#v", persisted)
	}
}

func TestExtractionWorkerPoolConcurrencyAndWakeup(t *testing.T) {
	db := setupConcurrentServiceTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.ExtractionTemplate{}, &entity.ExtractionBatch{}, &entity.ExtractionItem{}, &entity.DocumentExtraction{}); err != nil {
		t.Fatal(err)
	}
	insertUserTenantForAccessCheck(t, "user-1", "tenant-1")
	insertTestKB(t, "kb", "tenant-1", 0, 0, 0)
	insertTestDoc(t, "d1", "kb", 0, 0)
	insertTestDoc(t, "d2", "kb", 0, 0)
	insertTestDoc(t, "d3", "kb", 0, 0)

	ctx := documentTestContext(t.Context())
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var active atomic.Int32
	var maxActive atomic.Int32
	allStarted := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan string, 3)

	store := ExtractionStore{
		DB:      db,
		Workers: 3,
		// Very large idle poll interval proves CreateBatch wakeup triggers work
		// immediately instead of waiting for timer polling.
		pollMin: 30 * time.Second,
		pollMax: 30 * time.Second,
		wakeup:  make(chan struct{}, 1),
		runItem: func(_ context.Context, item *entity.ExtractionItem) (*ExtractionResult, error) {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			if cur == 3 {
				close(allStarted)
			}
			<-release
			active.Add(-1)
			finished <- item.DocID
			return &ExtractionResult{
				Model:  "test-model",
				Fields: []extractedValue{{Name: "doc", Value: item.DocID}},
			}, nil
		},
	}

	doneRun := make(chan struct{})
	go func() {
		defer close(doneRun)
		store.Run(runCtx, nil)
	}()

	// Let the dispatcher enter idle wait before enqueuing the batch.
	time.Sleep(40 * time.Millisecond)

	start := time.Now()
	cfg := ExtractionRequest{Mode: "prompt", Prompt: "抽取编号", Evidence: false}
	batch, err := store.CreateBatch(ctx, "kb", []string{"d1", "d2", "d3"}, cfg)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-allStarted:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected all 3 workers to run concurrently after wakeup; maxActive=%d", maxActive.Load())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("wakeup was too slow: %v", elapsed)
	}
	if got := maxActive.Load(); got != 3 {
		t.Fatalf("expected maxActive=3, got %d", got)
	}

	close(release)
	for i := 0; i < 3; i++ {
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for item %d to finish", i+1)
		}
	}

	// Wait briefly for finish() updates to commit before reading Batch detail.
	deadline := time.Now().Add(3 * time.Second)
	for {
		detail, err := store.Batch(ctx, batch.ID)
		if err != nil {
			t.Fatal(err)
		}
		doneCount := 0
		for _, it := range detail.Items {
			if it.Status == "done" {
				doneCount++
			}
		}
		if doneCount == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected all 3 items done, got %#v", detail.Items)
		}
		time.Sleep(20 * time.Millisecond)
	}

	cancel()
	select {
	case <-doneRun:
	case <-time.After(3 * time.Second):
		t.Fatal("worker pool did not exit promptly on context cancel")
	}
}

func TestExtractionWorkerCountEnv(t *testing.T) {
	t.Setenv("EXTRACTION_BATCH_CONCURRENCY", "")
	if got := extractionWorkerCount(0); got != defaultExtractionWorkers {
		t.Fatalf("default workers: got %d, want %d", got, defaultExtractionWorkers)
	}
	t.Setenv("EXTRACTION_BATCH_CONCURRENCY", "6")
	if got := extractionWorkerCount(0); got != 6 {
		t.Fatalf("env workers: got %d, want 6", got)
	}
	t.Setenv("EXTRACTION_BATCH_CONCURRENCY", "99")
	if got := extractionWorkerCount(0); got != maxExtractionWorkers {
		t.Fatalf("clamped workers: got %d, want %d", got, maxExtractionWorkers)
	}
	if got := extractionWorkerCount(2); got != 2 {
		t.Fatalf("explicit override: got %d, want 2", got)
	}
}
