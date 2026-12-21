package service

import (
	"context"
	"errors"

	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

// CheckDocumentAccess enforces dataset-level inheritance by default while
// supporting document-level ACL mode (kb.acl_mode = 'document'), where
// non-manager users must hold an explicit document grant to access a document.
func CheckDocumentAccess(ctx context.Context, documentID, datasetID string, operation permission.Operation) error {
	checker := permission.NewDatabaseChecker(dao.DB)

	// In document-level ACL mode, dataset-level Read/Write grants do not
	// automatically expose every document; only dataset managers/owners inherit
	// full access, and everyone else must have an explicit document grant.
	if dao.DB != nil && datasetID != "" {
		var kb entity.Knowledgebase
		if err := dao.DB.WithContext(ctx).Select("acl_mode").Where("id = ?", datasetID).Limit(1).Find(&kb).Error; err == nil &&
			kb.ACLMode == entity.DatasetACLModeDocument {
			if err := checker.CheckResource(ctx, permission.ResourceRef{
				Kind: permission.ResourceKindDataset,
				ID:   datasetID,
			}, permission.OperationShare); err == nil {
				return nil
			}
			return checker.CheckResource(ctx, permission.ResourceRef{
				Kind: permission.ResourceKindDocument,
				ID:   documentID,
			}, operation)
		}
	}

	datasetErr := checker.CheckResource(ctx, permission.ResourceRef{
		Kind: permission.ResourceKindDataset,
		ID:   datasetID,
	}, operation)
	if datasetErr == nil {
		return nil
	}
	if !errors.Is(datasetErr, permission.ErrPermissionDenied) && !errors.Is(datasetErr, permission.ErrMembershipNotFound) {
		return datasetErr
	}
	return checker.CheckResource(ctx, permission.ResourceRef{
		Kind: permission.ResourceKindDocument,
		ID:   documentID,
	}, operation)
}
