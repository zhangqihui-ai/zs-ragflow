//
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

func isSharedWorkspace(ctx context.Context, tenantID string) (bool, error) {
	if dao.DB == nil || tenantID == "" {
		return false, nil
	}
	var tenant entity.Tenant
	err := dao.DB.WithContext(ctx).Select("workspace_type").Where("id = ?", tenantID).Limit(1).Find(&tenant).Error
	if err != nil && dao.DB.Migrator().HasTable(&entity.Tenant{}) {
		return false, err
	}
	return tenant.SharesResources(), nil
}

// CreateWorkspace creates a named enterprise workspace and its initial owner.
func (s *TenantService) CreateWorkspace(ctx context.Context, name string) (*WorkspaceTeam, error) {
	userID := permission.UserIDFromContext(ctx)
	if userID == "" {
		return nil, permission.ErrUnauthenticated
	}
	name = strings.TrimSpace(name)
	if err := common.ValidateNameRunes(name, common.TenantNameLimit); err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, err.Error())
	}

	status := string(entity.StatusValid)
	tenant := entity.Tenant{
		ID: common.GenerateToken(), Name: &name, WorkspaceType: entity.WorkspaceEnterprise,
		Credit: 512, Status: &status, InviteEnabled: true,
	}
	err := dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dao.NewTenantDAO().Create(ctx, tx, &tenant); err != nil {
			return err
		}
		owner := entity.UserTenant{
			ID: common.GenerateToken(), UserID: userID, TenantID: tenant.ID,
			Role: TenantRoleOwner, InvitedBy: userID, Status: &status,
		}
		if err := tx.Create(&owner).Error; err != nil {
			return err
		}
		fileID := common.GenerateToken()
		return tx.Create(&entity.File{
			ID: fileID, ParentID: fileID, TenantID: tenant.ID,
			UserID: userID, CreatedBy: userID, Name: "/", Type: "folder",
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return &WorkspaceTeam{ID: tenant.ID, Name: name, WorkspaceType: tenant.WorkspaceType, Role: TenantRoleOwner}, nil
}

// RenameWorkspace changes the enterprise workspace display name.
func (s *TenantService) RenameWorkspace(ctx context.Context, tenantID, name string) error {
	name = strings.TrimSpace(name)
	if err := common.ValidateNameRunes(name, common.TenantNameLimit); err != nil {
		return common.NewCodedError(common.CodeBadRequest, err.Error())
	}
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		return dao.NewTenantDAO().Update(ctx, tx, tenantID, map[string]interface{}{"name": name})
	})
}

// ArchiveWorkspace deactivates an enterprise workspace and retains its data.
func (s *TenantService) ArchiveWorkspace(ctx context.Context, tenantID string) error {
	return withManagedWorkspace(ctx, tenantID, permission.TenantOwner, func(tx *gorm.DB) error {
		return dao.NewTenantDAO().Update(ctx, tx, tenantID, map[string]interface{}{"status": string(entity.StatusInvalid)})
	})
}

// SetWorkspaceMemberRole changes an active member's role or transfers ownership.
func (s *TenantService) SetWorkspaceMemberRole(ctx context.Context, tenantID, targetUserID, role string) error {
	if role != TenantRoleOwner && role != TenantRoleAdmin && role != TenantRoleNormal {
		return common.NewCodedError(common.CodeBadRequest, "invalid workspace member role")
	}
	workspaceTypes := []string{entity.WorkspaceEnterprise}
	if role != TenantRoleOwner {
		workspaceTypes = append(workspaceTypes, entity.WorkspacePersonal)
	}
	return withManagedWorkspaceTypes(ctx, tenantID, permission.TenantOwner, workspaceTypes, func(tx *gorm.DB) error {
		var target entity.UserTenant
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND user_id = ? AND status = ?", tenantID, targetUserID, entity.TenantMembershipStatusJoined).
			Take(&target).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return permission.ErrMembershipNotFound
		}
		if err != nil {
			return err
		}
		if target.Role == role {
			return nil
		}
		if target.Role == TenantRoleOwner {
			return common.NewCodedError(common.CodeConflict, "transfer ownership to another member first")
		}
		updates := map[string]interface{}{"role": role}
		if role == TenantRoleOwner {
			var owner entity.UserTenant
			if err := tx.Where("tenant_id = ? AND user_id = ?", tenantID, permission.UserIDFromContext(ctx)).
				Take(&owner).Error; err != nil {
				return err
			}
			for _, name := range defaultModelTypeNames {
				legacyField, idField, modelType, _ := defaultModelFields(name)
				modelName, modelID := defaultModelRefs(&owner, modelType)
				updates[legacyField] = modelName
				updates[idField] = nil
				if modelID != "" {
					updates[idField] = modelID
				}
			}
			if err := tx.Model(&owner).Update("role", TenantRoleAdmin).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&target).Updates(updates).Error; err != nil {
			return err
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.member.role_changed", "tenant_membership", target.ID, "", "", "update", 0, 0, target.Role, role)
	})
}

func withManagedWorkspace(ctx context.Context, tenantID string, requirement permission.TenantRequirement, update func(*gorm.DB) error) error {
	return withManagedWorkspaceTypes(ctx, tenantID, requirement, []string{entity.WorkspaceEnterprise}, update)
}

func withManagedWorkspaceTypes(ctx context.Context, tenantID string, requirement permission.TenantRequirement, workspaceTypes []string, update func(*gorm.DB) error) error {
	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var tenant entity.Tenant
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND workspace_type IN ? AND status = ?", tenantID, workspaceTypes, string(entity.StatusValid)).
			Take(&tenant).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return permission.ErrResourceNotFound
		}
		if err != nil {
			return err
		}
		if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, requirement); err != nil {
			return err
		}
		return update(tx)
	})
}
