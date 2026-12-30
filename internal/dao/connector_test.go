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

package dao

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"ragflow/internal/entity"
)

// setupConnectorTestDB initializes an in-memory SQLite database for Connector DAO tests.
func setupConnectorTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.NewReplacer("/", "_", " ", "_").Replace(t.Name()))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		TranslateError: true,
	})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("failed to get sql DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(&entity.Connector{}, &entity.Connector2Kb{}); err != nil {
		t.Fatalf("failed to migrate connector tables: %v", err)
	}
	return db
}

// TestListByDatasetIDTxCollapsesDuplicateLinks covers duplicate connector2kb rows
// for the same (connector, dataset) pair, which the unique-index-free schema allows.
func TestListByDatasetIDTxCollapsesDuplicateLinks(t *testing.T) {
	db := setupConnectorTestDB(t)

	connectors := []entity.Connector{
		{ID: "connector-a", TenantID: "tenant-1", Name: "A", Source: "s3", Status: "schedule", Config: entity.ConnectorConfig{}},
		{ID: "connector-b", TenantID: "tenant-1", Name: "B", Source: "oss", Status: "schedule", Config: entity.ConnectorConfig{}},
	}
	if err := db.Create(&connectors).Error; err != nil {
		t.Fatalf("create connectors: %v", err)
	}
	links := []entity.Connector2Kb{
		{ID: "link-a", ConnectorID: "connector-a", KbID: "dataset-1", AutoParse: "1"},
		{ID: "link-a-duplicate", ConnectorID: "connector-a", KbID: "dataset-1", AutoParse: "1"},
		{ID: "link-b", ConnectorID: "connector-b", KbID: "dataset-1", AutoParse: "0"},
		{ID: "link-other", ConnectorID: "connector-a", KbID: "dataset-2", AutoParse: "1"},
	}
	if err := db.Create(&links).Error; err != nil {
		t.Fatalf("create connector links: %v", err)
	}

	got, err := NewConnectorDAO().ListByDatasetIDTx(context.Background(), db, "dataset-1")
	if err != nil {
		t.Fatalf("ListByDatasetIDTx failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 connectors for dataset-1, got %d: %#v", len(got), got)
	}

	seen := make(map[string]string, len(got))
	for _, item := range got {
		if _, ok := seen[item.ID]; ok {
			t.Fatalf("duplicate connector %q returned", item.ID)
		}
		seen[item.ID] = item.AutoParse
	}
	if seen["connector-a"] != "1" || seen["connector-b"] != "0" {
		t.Fatalf("unexpected auto_parse values: %#v", seen)
	}
}

func TestListByTenantID_AggregatesLinkedKBsAndNestedManagedCount(t *testing.T) {
	db := setupConnectorTestDB(t)
	if err := db.AutoMigrate(
		&entity.File{},
		&entity.File2Document{},
		&entity.Document{},
		&entity.Knowledgebase{},
		&entity.SyncLogs{},
	); err != nil {
		t.Fatalf("auto-migrate: %v", err)
	}

	tenantID := "tenant-1"
	conn := entity.Connector{
		ID:             "conn-minio",
		TenantID:       tenantID,
		Name:           "测试minio",
		Source:         "minio",
		Status:         SyncStatusSchedule,
		TargetFolderID: "sync-dir",
		Config:         entity.ConnectorConfig{},
	}
	if err := db.Create(&conn).Error; err != nil {
		t.Fatalf("create connector: %v", err)
	}

	kbs := []entity.Knowledgebase{
		{ID: "kb-a", TenantID: tenantID, Name: "Alpha KB"},
		{ID: "kb-b", TenantID: tenantID, Name: "Beta KB"},
		{ID: "kb-c", TenantID: tenantID, Name: "Gamma KB"},
	}
	if err := db.Create(&kbs).Error; err != nil {
		t.Fatalf("create knowledgebases: %v", err)
	}

	files := []entity.File{
		{ID: "sync-dir", TenantID: tenantID, ParentID: "root", Name: "测试minio", Type: "folder"},
		{ID: "old-dir", TenantID: tenantID, ParentID: "root", Name: "old", Type: "folder"},
		{ID: "f1", TenantID: tenantID, ParentID: "sync-dir", Name: "faq.txt", Type: "doc", ConnectorID: conn.ID},
		{ID: "sub", TenantID: tenantID, ParentID: "sync-dir", Name: "docs", Type: "folder", ConnectorID: conn.ID},
		{ID: "f2", TenantID: tenantID, ParentID: "sub", Name: "guide.md", Type: "doc", ConnectorID: conn.ID},
		{ID: "f3", TenantID: tenantID, ParentID: "sub", Name: "runbook.md", Type: "doc", ConnectorID: conn.ID},
		{ID: "old", TenantID: tenantID, ParentID: "old-dir", Name: "stale.txt", Type: "doc", ConnectorID: conn.ID},
		{ID: "manual", TenantID: tenantID, ParentID: "sync-dir", Name: "manual.txt", Type: "doc", ConnectorID: ""},
	}
	if err := db.Create(&files).Error; err != nil {
		t.Fatalf("create files: %v", err)
	}

	strPtr := func(s string) *string { return &s }
	docs := []entity.Document{
		{ID: "doc-1", KbID: "kb-a", Name: strPtr("faq.txt"), ParserConfig: entity.JSONMap{}},
		{ID: "doc-2", KbID: "kb-b", Name: strPtr("guide.md"), ParserConfig: entity.JSONMap{}},
		{ID: "doc-old", KbID: "kb-a", Name: strPtr("stale.txt"), ParserConfig: entity.JSONMap{}},
	}
	if err := db.Create(&docs).Error; err != nil {
		t.Fatalf("create documents: %v", err)
	}

	f2ds := []entity.File2Document{
		{ID: "f2d-1", FileID: strPtr("f1"), DocumentID: strPtr("doc-1")},
		{ID: "f2d-2", FileID: strPtr("f2"), DocumentID: strPtr("doc-2")},
		{ID: "f2d-old", FileID: strPtr("old"), DocumentID: strPtr("doc-old")},
	}
	if err := db.Create(&f2ds).Error; err != nil {
		t.Fatalf("create file2document links: %v", err)
	}

	c2ks := []entity.Connector2Kb{
		{ID: "c2k-b", ConnectorID: conn.ID, KbID: "kb-b", AutoParse: "1"},
		{ID: "c2k-c", ConnectorID: conn.ID, KbID: "kb-c", AutoParse: "1"},
	}
	if err := db.Create(&c2ks).Error; err != nil {
		t.Fatalf("create connector2kb links: %v", err)
	}

	got, err := NewConnectorDAO().ListByTenantID(context.Background(), db, tenantID)
	if err != nil {
		t.Fatalf("ListByTenantID failed: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 connector, got %d", len(got))
	}
	item := got[0]
	if item.ManagedCount != 3 {
		t.Fatalf("ManagedCount = %d, want 3", item.ManagedCount)
	}
	if len(item.KBIDs) != 2 {
		t.Fatalf("KBIDs = %v, want 2 connector2kb items (kb-b, kb-c)", item.KBIDs)
	}
	for _, id := range item.KBIDs {
		if id == "kb-a" {
			t.Fatalf("KBIDs unexpectedly contains file2document-only kb-a: %v", item.KBIDs)
		}
	}
	wantLinked := []ConnectorLinkedKB{
		{KBID: "kb-a", KBName: "Alpha KB"},
		{KBID: "kb-b", KBName: "Beta KB"},
		{KBID: "kb-c", KBName: "Gamma KB"},
	}
	if len(item.LinkedKBs) != len(wantLinked) {
		t.Fatalf("LinkedKBs = %+v, want %+v", item.LinkedKBs, wantLinked)
	}
	for i := range wantLinked {
		if item.LinkedKBs[i] != wantLinked[i] {
			t.Fatalf("LinkedKBs[%d] = %+v, want %+v", i, item.LinkedKBs[i], wantLinked[i])
		}
	}
}
