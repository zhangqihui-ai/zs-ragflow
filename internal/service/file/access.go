package file

import (
	"context"
	"errors"

	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func checkFileAccess(ctx context.Context, file *entity.File, operation permission.Operation) error {
	if file == nil || file.SourceType == entity.WorkbookSource {
		return permission.ErrResourceNotFound
	}
	kind := permission.ResourceKindFile
	if file.Type == FileTypeFolder {
		kind = permission.ResourceKindFolder
	}
	return permission.NewDatabaseChecker(dao.DB).CheckResource(ctx, permission.ResourceRef{
		Kind: kind,
		ID:   file.ID,
	}, operation)
}

func (s *FileService) checkFileTreeAccess(ctx context.Context, file *entity.File, operation permission.Operation) error {
	if file == nil || file.SourceType == entity.WorkbookSource {
		return permission.ErrResourceNotFound
	}
	entries := []entity.File{*file}
	if file.Type == FileTypeFolder {
		descendants, err := s.fileDAO.ListDescendants(ctx, dao.DB, file.ID)
		if err != nil {
			return err
		}
		entries = append(entries, descendants...)
	}

	const permissionBatchSize = 500
	checker := permission.NewDatabaseChecker(dao.DB)
	for start := 0; start < len(entries); start += permissionBatchSize {
		end := start + permissionBatchSize
		if end > len(entries) {
			end = len(entries)
		}
		var folders []string
		refs := make([]permission.ResourceRef, 0, end-start)
		for _, entry := range entries[start:end] {
			if entry.SourceType == FileSourceDataset {
				return permission.ErrPermissionDenied
			}
			kind := permission.ResourceKindFile
			if entry.Type == FileTypeFolder {
				kind = permission.ResourceKindFolder
				folders = append(folders, entry.ID)
			}
			refs = append(refs, permission.ResourceRef{Kind: kind, ID: entry.ID})
		}
		if len(folders) > 0 && (operation == permission.OperationDelete || operation == permission.OperationUpdate) {
			var n int64
			if err := dao.DB.WithContext(ctx).Model(&entity.Connector{}).Where("tenant_id = ? AND target_folder_id IN ?", file.TenantID, folders).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return errors.New("该目录或子目录正被外部文档源使用，请先更改同步目标")
			}
		}
		accessible, err := checker.FilterResources(ctx, refs, operation)
		if err != nil {
			return err
		}
		if len(accessible) != len(refs) {
			return permission.ErrPermissionDenied
		}
	}
	return nil
}
