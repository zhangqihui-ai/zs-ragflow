package dao

import (
	"context"
	"fmt"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type WorkspaceStorage struct {
	TenantID     string
	UsedBytes    int64
	DatasetCount int64
}

// ListWorkspaceStorage counts knowledge bases and their source document bytes.
func ListWorkspaceStorage(ctx context.Context, db *gorm.DB, tenantIDs []string) ([]WorkspaceStorage, error) {
	var usage []WorkspaceStorage
	err := db.WithContext(ctx).Table("knowledgebase AS kb").
		Select("kb.tenant_id, COUNT(DISTINCT kb.id) AS dataset_count, COALESCE(SUM(doc.size), 0) AS used_bytes").
		Joins("LEFT JOIN document AS doc ON doc.kb_id = kb.id").
		Where("kb.tenant_id IN ? AND kb.status = ?", tenantIDs, string(entity.StatusValid)).
		Group("kb.tenant_id").Scan(&usage).Error
	return usage, err
}

// LockActiveWorkspace serializes writes that change workspace capacity or contents.
func LockActiveWorkspace(ctx context.Context, tx *gorm.DB, tenantID string) (*entity.Tenant, error) {
	var tenant entity.Tenant
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Take(&tenant, "id = ? AND status = ?", tenantID, string(entity.StatusValid)).Error
	return &tenant, err
}

// CheckWorkspaceStorage checks additional bytes under the workspace row lock.
func CheckWorkspaceStorage(ctx context.Context, tx *gorm.DB, tenant *entity.Tenant, additionalBytes int64) error {
	if additionalBytes <= 0 {
		return nil
	}
	rows, err := ListWorkspaceStorage(ctx, tx, []string{tenant.ID})
	if err != nil {
		return err
	}
	var used int64
	if len(rows) > 0 {
		used = rows[0].UsedBytes
	}
	if additionalBytes > tenant.StorageQuotaBytes-used {
		return common.NewCodedError(common.CodeBillingStorageInsufficient,
			fmt.Sprintf("空间知识库存储配额不足，已用 %d 字节，上限 %d 字节，本次新增需要 %d 字节。", used, tenant.StorageQuotaBytes, additionalBytes))
	}
	return nil
}
