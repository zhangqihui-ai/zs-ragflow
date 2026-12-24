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

package service

import (
	"context"
	"errors"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ResourceGrantItem struct {
	ID             string `json:"id"`
	TenantID       string `json:"tenant_id"`
	ResourceKind   string `json:"resource_kind"`
	ResourceID     string `json:"resource_id"`
	SubjectType    string `json:"subject_type"`
	SubjectID      string `json:"subject_id"`
	SubjectName    string `json:"subject_name"`
	SubjectDetail  string `json:"subject_detail,omitempty"`
	PermissionMask int32  `json:"permission_mask"`
	GrantedBy      string `json:"granted_by"`
	ExpiresAt      *int64 `json:"expires_at,omitempty"`
}

type UpsertResourceGrantEntry struct {
	SubjectType    string `json:"subject_type" binding:"required"`
	SubjectID      string `json:"subject_id" binding:"required"`
	PermissionMask int32  `json:"permission_mask" binding:"required"`
	ExpiresAt      *int64 `json:"expires_at"`
}

type UpsertResourceGrantsInput struct {
	ResourceKind string                     `json:"resource_kind" binding:"required"`
	ResourceID   string                     `json:"resource_id" binding:"required"`
	Grants       []UpsertResourceGrantEntry `json:"grants" binding:"required"`
}

type TransferResourceOwnerInput struct {
	ResourceKind   string `json:"resource_kind" binding:"required"`
	ResourceID     string `json:"resource_id" binding:"required"`
	NewOwnerUserID string `json:"new_owner_user_id" binding:"required"`
}

func normalizeGrantMask(mask int32) (int32, bool) {
	switch mask {
	case permission.ResourcePermissionRead:
		return permission.ResourcePermissionRead, true
	case permission.ResourcePermissionWrite, permission.ResourcePermissionRead | permission.ResourcePermissionWrite:
		return permission.ResourcePermissionWrite, true
	case permission.ResourcePermissionManage,
		permission.ResourcePermissionRead | permission.ResourcePermissionWrite | permission.ResourcePermissionManage:
		return permission.ResourcePermissionManage, true
	default:
		return 0, false
	}
}

func (s *TenantService) ListResourceGrants(ctx context.Context, tenantID, resourceKind, resourceID string) ([]ResourceGrantItem, error) {
	ref := permission.ResourceRef{Kind: permission.ResourceKind(strings.TrimSpace(resourceKind)), ID: strings.TrimSpace(resourceID)}
	if ref.Kind == "" || ref.ID == "" {
		return nil, common.NewCodedError(common.CodeBadRequest, "请指定资源类型和资源 ID")
	}
	checker := permission.NewDatabaseChecker(dao.DB)
	if err := checker.CheckResource(ctx, ref, permission.OperationShare); err != nil {
		return nil, err
	}

	var rows []entity.ResourceGrant
	if err := dao.DB.WithContext(ctx).
		Where("tenant_id = ? AND resource_kind = ? AND resource_id = ?", tenantID, string(ref.Kind), ref.ID).
		Order("permission_mask DESC, subject_type ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}

	userIDs := make([]string, 0)
	deptIDs := make([]string, 0)
	for _, r := range rows {
		switch r.SubjectType {
		case entity.GrantSubjectUser:
			userIDs = append(userIDs, r.SubjectID)
		case entity.GrantSubjectDepartment:
			deptIDs = append(deptIDs, r.SubjectID)
		}
	}

	usersByID := make(map[string]entity.User)
	if len(userIDs) > 0 {
		var users []entity.User
		if err := dao.DB.WithContext(ctx).Select("id", "nickname", "email").Where("id IN ?", userIDs).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, u := range users {
			usersByID[u.ID] = u
		}
	}

	deptsByID := make(map[string]entity.WorkspaceDepartment)
	if len(deptIDs) > 0 {
		var depts []entity.WorkspaceDepartment
		if err := dao.DB.WithContext(ctx).Select("id", "name", "kind").Where("tenant_id = ? AND id IN ?", tenantID, deptIDs).Find(&depts).Error; err != nil {
			return nil, err
		}
		for _, d := range depts {
			deptsByID[d.ID] = d
		}
	}

	items := make([]ResourceGrantItem, 0, len(rows))
	for _, r := range rows {
		item := ResourceGrantItem{
			ID:             r.ID,
			TenantID:       r.TenantID,
			ResourceKind:   r.ResourceKind,
			ResourceID:     r.ResourceID,
			SubjectType:    r.SubjectType,
			SubjectID:      r.SubjectID,
			PermissionMask: r.PermissionMask,
			GrantedBy:      r.GrantedBy,
			ExpiresAt:      r.ExpiresAt,
		}
		switch r.SubjectType {
		case entity.GrantSubjectUser:
			if u, ok := usersByID[r.SubjectID]; ok {
				item.SubjectName = u.Nickname
				item.SubjectDetail = u.Email
			}
		case entity.GrantSubjectDepartment:
			if d, ok := deptsByID[r.SubjectID]; ok {
				item.SubjectName = d.Name
				item.SubjectDetail = d.Kind
			}
		case entity.GrantSubjectTenant:
			item.SubjectName = "空间全员"
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *TenantService) UpsertResourceGrants(ctx context.Context, tenantID string, input UpsertResourceGrantsInput) error {
	ref := permission.ResourceRef{Kind: permission.ResourceKind(strings.TrimSpace(input.ResourceKind)), ID: strings.TrimSpace(input.ResourceID)}
	if ref.Kind == "" || ref.ID == "" || len(input.Grants) == 0 || len(input.Grants) > 100 {
		return common.NewCodedError(common.CodeBadRequest, "请提供有效的资源及 1 至 100 条授权项")
	}

	if ref.Kind == permission.ResourceKindDataset {
		return common.NewCodedError(common.CodeConflict, "请在知识库修改弹窗中调整可见范围")
	}
	actorID := permission.UserIDFromContext(ctx)
	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		checker := permission.NewLockingDatabaseChecker(tx)
		access, err := checker.ResolveAccess(ctx, ref)
		if err != nil {
			return err
		}
		if access.TenantID != tenantID || !access.Allows(permission.OperationShare) {
			return permission.ErrPermissionDenied
		}
		if feat := permission.NormalizeRoleFeature(permission.Feature(ref.Kind)); feat != "" {
			if err := checker.CheckFeature(ctx, permission.Feature(feat), permission.ActionShare); err != nil {
				return err
			}
		}
		callerCeiling := access.PermissionMask
		if callerCeiling == 0 {
			callerCeiling = permission.ResourcePermissionManage
		}

		for _, entry := range input.Grants {
			mask, ok := normalizeGrantMask(entry.PermissionMask)
			if !ok {
				return common.NewCodedError(common.CodeBadRequest, "授权权限仅支持只读、可编辑或管理")
			}
			if mask > callerCeiling {
				return common.NewCodedError(common.CodeForbidden, "不能授出高于自身权限的访问级别")
			}
			subjectType := strings.TrimSpace(entry.SubjectType)
			subjectID := strings.TrimSpace(entry.SubjectID)
			switch subjectType {
			case entity.GrantSubjectUser:
				var count int64
				if err := tx.Model(&entity.UserTenant{}).
					Where("tenant_id = ? AND user_id = ? AND status = ?", tenantID, subjectID, entity.TenantMembershipStatusJoined).
					Count(&count).Error; err != nil {
					return err
				}
				if count == 0 {
					return common.NewCodedError(common.CodeBadRequest, "目标用户不是当前空间的正式成员")
				}
			case entity.GrantSubjectDepartment:
				if err := loadWorkspaceDepartment(tx, tenantID, subjectID); err != nil {
					return common.NewCodedError(common.CodeBadRequest, "目标部门不属于当前空间")
				}
			case entity.GrantSubjectTenant:
				if subjectID != tenantID {
					return common.NewCodedError(common.CodeBadRequest, "不能跨空间授权")
				}
			default:
				return common.NewCodedError(common.CodeBadRequest, "不支持的授权主体类型")
			}

			var existing entity.ResourceGrant
			findErr := tx.Where("tenant_id = ? AND resource_kind = ? AND resource_id = ? AND subject_type = ? AND subject_id = ?",
				tenantID, string(ref.Kind), ref.ID, subjectType, subjectID).Take(&existing).Error
			if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return findErr
			}
			var beforeMask int32
			if findErr == nil {
				if existing.PermissionMask&permission.ResourcePermissionOwner != 0 {
					return common.NewCodedError(common.CodeConflict, "不能直接修改所有权授权，请使用所有权转交")
				}
				beforeMask = existing.PermissionMask
				if err := tx.Model(&entity.ResourceGrant{}).Where("id = ?", existing.ID).
					Updates(map[string]interface{}{
						"permission_mask": mask,
						"granted_by":      actorID,
						"expires_at":      entry.ExpiresAt,
					}).Error; err != nil {
					return err
				}
			} else {
				grant := entity.ResourceGrant{
					ID:             common.GenerateToken(),
					TenantID:       tenantID,
					ResourceKind:   string(ref.Kind),
					ResourceID:     ref.ID,
					SubjectType:    subjectType,
					SubjectID:      subjectID,
					PermissionMask: mask,
					GrantedBy:      actorID,
					ExpiresAt:      entry.ExpiresAt,
				}
				if err := tx.Create(&grant).Error; err != nil {
					return err
				}
			}
			if err := recordTenantPermissionChange(ctx, tx, tenantID, "resource.grant.updated",
				subjectType, subjectID, string(ref.Kind), ref.ID, "grant", beforeMask, mask, nil, entry); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *TenantService) DeleteResourceGrant(ctx context.Context, tenantID, grantID string) error {
	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var grant entity.ResourceGrant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, grantID).Take(&grant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return permission.ErrResourceNotFound
			}
			return err
		}
		if grant.ResourceKind == string(permission.ResourceKindDataset) {
			return permission.ErrPermissionDenied
		}
		ref := permission.ResourceRef{Kind: permission.ResourceKind(grant.ResourceKind), ID: grant.ResourceID}
		checker := permission.NewLockingDatabaseChecker(tx)
		if err := checker.CheckResource(ctx, ref, permission.OperationShare); err != nil {
			return err
		}
		if feat := permission.NormalizeRoleFeature(permission.Feature(ref.Kind)); feat != "" {
			if err := checker.CheckFeature(ctx, permission.Feature(feat), permission.ActionShare); err != nil {
				return err
			}
		}
		if grant.PermissionMask&permission.ResourcePermissionOwner != 0 {
			return common.NewCodedError(common.CodeConflict, "不能撤销所有权授权，请先转交所有权")
		}
		if err := tx.Where("tenant_id = ? AND id = ?", tenantID, grantID).Delete(&entity.ResourceGrant{}).Error; err != nil {
			return err
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "resource.grant.revoked",
			grant.SubjectType, grant.SubjectID, grant.ResourceKind, grant.ResourceID, "revoke", grant.PermissionMask, 0, grant, nil)
	})
}

func (s *TenantService) TransferResourceOwner(ctx context.Context, tenantID string, input TransferResourceOwnerInput) error {
	ref := permission.ResourceRef{Kind: permission.ResourceKind(strings.TrimSpace(input.ResourceKind)), ID: strings.TrimSpace(input.ResourceID)}
	newOwnerID := strings.TrimSpace(input.NewOwnerUserID)
	if ref.Kind == "" || ref.ID == "" || newOwnerID == "" {
		return common.NewCodedError(common.CodeBadRequest, "请指定资源和新的所有者")
	}
	actorID := permission.UserIDFromContext(ctx)

	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		checker := permission.NewLockingDatabaseChecker(tx)
		access, err := checker.ResolveAccess(ctx, ref)
		if err != nil {
			return err
		}
		if access.TenantID != tenantID {
			return permission.ErrPermissionDenied
		}
		// Only current resource owner or workspace admin (for non-private resources) can transfer ownership.
		isOwner := access.PermissionMask&permission.ResourcePermissionOwner != 0 || access.Source == permission.AccessSourceOwner
		if !isOwner {
			if err := checker.CheckTenant(ctx, tenantID, permission.TenantAdmin); err != nil {
				return permission.ErrPermissionDenied
			}
		}

		var memberCount int64
		if err := tx.Model(&entity.UserTenant{}).
			Where("tenant_id = ? AND user_id = ? AND status = ? AND role <> ?", tenantID, newOwnerID, entity.TenantMembershipStatusJoined, TenantRoleViewer).
			Count(&memberCount).Error; err != nil {
			return err
		}
		if memberCount == 0 {
			return common.NewCodedError(common.CodeBadRequest, "新所有者必须是当前企业中有编辑权限的正式成员")
		}

		prior := tx.Model(&entity.ResourceGrant{}).Where("tenant_id = ? AND resource_kind = ? AND resource_id = ? AND permission_mask >= ?", tenantID, string(ref.Kind), ref.ID, permission.ResourcePermissionOwner)
		if ref.Kind == permission.ResourceKindDataset {
			err = prior.Delete(&entity.ResourceGrant{}).Error
		} else {
			err = prior.Update("permission_mask", permission.ResourcePermissionManage).Error
		}
		if err != nil {
			return err
		}

		newOwnerGrant := entity.ResourceGrant{
			ID:             common.GenerateToken(),
			TenantID:       tenantID,
			ResourceKind:   string(ref.Kind),
			ResourceID:     ref.ID,
			SubjectType:    entity.GrantSubjectUser,
			SubjectID:      newOwnerID,
			PermissionMask: permission.ResourcePermissionOwner,
			GrantedBy:      actorID,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "resource_kind"}, {Name: "resource_id"}, {Name: "subject_type"}, {Name: "subject_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"permission_mask", "granted_by", "expires_at"}),
		}).Create(&newOwnerGrant).Error; err != nil {
			return err
		}

		if ref.Kind == permission.ResourceKindDataset {
			if err := tx.Model(&entity.Knowledgebase{}).
				Where("tenant_id = ? AND id = ?", tenantID, ref.ID).
				Updates(map[string]interface{}{"created_by": newOwnerID, "user_id": newOwnerID}).Error; err != nil {
				return err
			}
		}

		return recordTenantPermissionChange(ctx, tx, tenantID, "resource.owner.transferred",
			entity.GrantSubjectUser, newOwnerID, string(ref.Kind), ref.ID, "transfer_owner",
			0, permission.ResourcePermissionOwner, map[string]string{"actor": actorID}, map[string]string{"new_owner": newOwnerID})
	})
}
