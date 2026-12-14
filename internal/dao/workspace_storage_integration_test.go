//go:build integration

package dao

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

func TestWorkspaceStorageSerializesConcurrentWrites(t *testing.T) {
	dsn := os.Getenv("RAGFLOW_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("RAGFLOW_TEST_MYSQL_DSN must point to an isolated test database")
	}
	db, err := gorm.Open(newMigrationAwareDialector(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []any{&entity.Tenant{}, &entity.Knowledgebase{}, &entity.Document{}} {
		if db.Migrator().HasTable(model) {
			t.Fatalf("test database already contains %T", model)
		}
	}
	if err := db.AutoMigrate(&entity.Tenant{}, &entity.Knowledgebase{}, &entity.Document{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := db.Create(&entity.Tenant{ID: "workspace", StorageQuotaBytes: 10}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.Knowledgebase{ID: "kb", Name: "Dataset", TenantID: "workspace"}).Error; err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			<-start
			results <- db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				tenant, err := LockActiveWorkspace(ctx, tx, "workspace")
				if err != nil {
					return err
				}
				if err := CheckWorkspaceStorage(ctx, tx, tenant, 6); err != nil {
					return err
				}
				return tx.Create(&entity.Document{ID: fmt.Sprintf("doc-%d", i), KbID: "kb", Size: 6, ParserConfig: entity.JSONMap{}}).Error
			})
		}()
	}
	close(start)
	var accepted, rejected int
	for range 2 {
		err := <-results
		var coded *common.CodedError
		switch {
		case err == nil:
			accepted++
		case errors.As(err, &coded) && coded.Code == common.CodeBillingStorageInsufficient:
			rejected++
		default:
			t.Fatalf("concurrent write failed: %v", err)
		}
	}
	if accepted != 1 || rejected != 1 {
		t.Fatalf("accepted = %d, rejected = %d", accepted, rejected)
	}
}
