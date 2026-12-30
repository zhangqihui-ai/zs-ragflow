package service

import (
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestConnectorTargetsRemoveMissingDataset(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.Connector{}, &entity.Connector2Kb{}, &entity.SyncLogs{}); err != nil {
		t.Fatal(err)
	}
	ctx := permission.WithIdentity(t.Context(), "u1", "t1")
	c := &entity.Connector{ID: "db", TenantID: "t1", UserID: "u1", Source: "mysql", Config: entity.ConnectorConfig{}}
	if err := db.Create(c).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"db", "other"} {
		if err := db.Create(&entity.Connector2Kb{ID: id, ConnectorID: id, KbID: "missing"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := (&ConnectorTargets{}).apply(ctx, db, c); err != nil {
		t.Fatal(err)
	}
	var links []entity.Connector2Kb
	if err := db.Find(&links).Error; err != nil || len(links) != 1 || links[0].ConnectorID != "other" {
		t.Fatalf("unexpected remaining links: %v, %v", links, err)
	}
	if err := (&ConnectorTargets{KBIDs: []string{"missing"}}).apply(ctx, db, c); err == nil {
		t.Fatal("accepted a missing dataset")
	}
}

func TestConnectorTargetsAutoFolder(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.Connector{}, &entity.Connector2Kb{}, &entity.SyncLogs{}, &entity.File{}); err != nil {
		t.Fatal(err)
	}
	ctx := permission.WithIdentity(t.Context(), "u1", "t1")
	root := &entity.File{ID: "root-t1", ParentID: "root-t1", TenantID: "t1", UserID: "u1", CreatedBy: "u1", Name: "/", Type: "folder"}
	if err := db.Create(root).Error; err != nil {
		t.Fatal(err)
	}
	c := &entity.Connector{
		ID:       "conn-minio",
		UserID:   "u1",
		TenantID: "t1",
		Name:     "minio/zqh",
		Source:   "minio",
		Config:   entity.ConnectorConfig{},
	}
	if err := db.Create(c).Error; err != nil {
		t.Fatal(err)
	}
	targets := &ConnectorTargets{AutoFolder: true}
	if err := targets.apply(ctx, db, c); err != nil {
		t.Fatalf("targets.apply(AutoFolder): %v", err)
	}
	if targets.FolderID == "" || c.TargetFolderID != targets.FolderID {
		t.Fatalf("expected TargetFolderID set, got targets=%q conn=%q", targets.FolderID, c.TargetFolderID)
	}
	var folder entity.File
	if err := db.Where("id = ?", targets.FolderID).First(&folder).Error; err != nil {
		t.Fatalf("load created folder: %v", err)
	}
	if folder.ParentID != root.ID || folder.Name != "minio_zqh" || folder.Type != "folder" {
		t.Fatalf("unexpected auto folder: %+v", folder)
	}
	var persisted entity.Connector
	if err := db.Where("id = ?", c.ID).First(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.TargetFolderID != folder.ID {
		t.Fatalf("connector target_folder_id = %q, want %q", persisted.TargetFolderID, folder.ID)
	}
	// Duplicate connector name gets deduplicated cleanly.
	c2 := &entity.Connector{ID: "conn-minio-2", UserID: "u1", TenantID: "t1", Name: "minio/zqh", Source: "minio", Config: entity.ConnectorConfig{}}
	if err := db.Create(c2).Error; err != nil {
		t.Fatal(err)
	}
	targets2 := &ConnectorTargets{AutoFolder: true}
	if err := targets2.apply(ctx, db, c2); err != nil {
		t.Fatalf("targets2.apply(AutoFolder): %v", err)
	}
	var folder2 entity.File
	if err := db.Where("id = ?", targets2.FolderID).First(&folder2).Error; err != nil {
		t.Fatal(err)
	}
	if folder2.Name == folder.Name {
		t.Fatalf("expected deduplicated folder name, both got %q", folder2.Name)
	}
	// SQL connector rejects AutoFolder.
	sqlConn := &entity.Connector{ID: "conn-sql", UserID: "u1", TenantID: "t1", Name: "db", Source: "mysql", Config: entity.ConnectorConfig{}}
	if err := (&ConnectorTargets{AutoFolder: true}).apply(ctx, db, sqlConn); err == nil {
		t.Fatal("expected SQL connector to reject AutoFolder")
	}
}
