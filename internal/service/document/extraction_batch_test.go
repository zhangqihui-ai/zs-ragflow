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
	"errors"
	"ragflow/internal/entity"
	"testing"
	"time"
)

func TestExtractionPersistence(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.ExtractionTemplate{}, &entity.ExtractionBatch{}, &entity.ExtractionItem{}); err != nil {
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
}
