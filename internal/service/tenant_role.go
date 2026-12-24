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

var SupportedRoleFeatures = []string{
	"dataset",
	"document",
	"chat",
	"agent",
	"model",
	"mcp",
	"connector",
	"audit",
}

// platformFeatureCeiling defines the maximum feature action mask allowed per
// platform base_role so tenant admins can narrow, never escalate, capabilities.
func platformFeatureCeiling(baseRole, feature string) int32 {
	return permission.PlatformFeatureCeiling(permission.TenantRole(baseRole), feature)
}

// resolveAssignableWorkspaceRole validates either a built-in role or a custom
// tenant_role ID belonging to tenantID, returning (storedRoleValue, baseRole, err).
func resolveAssignableWorkspaceRole(tx *gorm.DB, tenantID, role string, allowOwner bool) (string, string, error) {
	role = strings.TrimSpace(role)
	if role == "editor" {
		role = TenantRoleNormal
	}
	switch role {
	case TenantRoleOwner:
		if !allowOwner {
			return "", "", common.NewCodedError(common.CodeBadRequest, "invalid workspace member role")
		}
		return role, role, nil
	case TenantRoleAdmin, TenantRoleNormal, TenantRoleViewer:
		return role, role, nil
	}
	if role != "" && tx != nil && tx.Migrator().HasTable(&entity.TenantRole{}) {
		var tr entity.TenantRole
		err := tx.Select("id", "base_role", "is_builtin").
			Where("tenant_id = ? AND id = ?", tenantID, role).
			Take(&tr).Error
		if err == nil {
			base := strings.TrimSpace(tr.BaseRole)
			switch base {
			case TenantRoleOwner:
				if !allowOwner {
					return "", "", common.NewCodedError(common.CodeBadRequest, "invalid workspace member role")
				}
				return TenantRoleOwner, TenantRoleOwner, nil
			case TenantRoleAdmin, TenantRoleNormal, TenantRoleViewer:
				if tr.IsBuiltin {
					return base, base, nil
				}
				return tr.ID, base, nil
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", err
		}
	}
	return "", "", common.NewCodedError(common.CodeBadRequest, "invalid workspace member role")
}

// resolveEffectiveBaseRole maps a stored user_tenant.role (built-in or custom role ID)
// to its platform base role.
func resolveEffectiveBaseRole(tx *gorm.DB, tenantID, storedRole string) (string, error) {
	storedRole = strings.TrimSpace(storedRole)
	switch storedRole {
	case TenantRoleOwner, TenantRoleAdmin, TenantRoleNormal, TenantRoleViewer:
		return storedRole, nil
	case "":
		return "", nil
	}
	if tx != nil && tx.Migrator().HasTable(&entity.TenantRole{}) {
		var tr entity.TenantRole
		err := tx.Select("base_role").
			Where("tenant_id = ? AND id = ?", tenantID, storedRole).
			Take(&tr).Error
		if err == nil {
			return strings.TrimSpace(tr.BaseRole), nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", err
		}
	}
	return storedRole, nil
}

type TenantRolePermissionItem struct {
	Feature    string `json:"feature"`
	ActionMask int32  `json:"action_mask"`
}

type TenantRoleResponse struct {
	ID          string                     `json:"id"`
	TenantID    string                     `json:"tenant_id"`
	Name        string                     `json:"name"`
	BaseRole    string                     `json:"base_role"`
	IsBuiltin   bool                       `json:"is_builtin"`
	IsDefault   bool                       `json:"is_default"`
	Description string                     `json:"description"`
	Permissions []TenantRolePermissionItem `json:"permissions"`
}

type SaveTenantRoleInput struct {
	Name        string                     `json:"name" binding:"required"`
	BaseRole    string                     `json:"base_role"`
	Description string                     `json:"description"`
	IsDefault   *bool                      `json:"is_default"`
	Permissions []TenantRolePermissionItem `json:"permissions"`
}

func (s *TenantService) ListTenantRoles(ctx context.Context, tenantID string) ([]TenantRoleResponse, error) {
	if err := permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantMember); err != nil {
		return nil, err
	}
	var roles []entity.TenantRole
	if err := dao.DB.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("is_builtin DESC, name ASC, id ASC").
		Find(&roles).Error; err != nil {
		return nil, err
	}
	var perms []entity.TenantRolePermission
	if len(roles) > 0 {
		if err := dao.DB.WithContext(ctx).
			Where("tenant_id = ?", tenantID).
			Find(&perms).Error; err != nil {
			return nil, err
		}
	}
	permByRole := make(map[string]map[string]int32, len(roles))
	for _, p := range perms {
		if permByRole[p.RoleID] == nil {
			permByRole[p.RoleID] = make(map[string]int32)
		}
		permByRole[p.RoleID][p.Feature] = p.ActionMask
	}

	result := make([]TenantRoleResponse, 0, len(roles))
	for _, r := range roles {
		items := make([]TenantRolePermissionItem, 0, len(SupportedRoleFeatures))
		for _, feat := range SupportedRoleFeatures {
			ceiling := platformFeatureCeiling(r.BaseRole, feat)
			mask := ceiling
			if overrides, ok := permByRole[r.ID]; ok {
				if custom, exists := overrides[feat]; exists {
					mask = custom & ceiling
				}
			}
			items = append(items, TenantRolePermissionItem{Feature: feat, ActionMask: mask})
		}
		result = append(result, TenantRoleResponse{
			ID:          r.ID,
			TenantID:    r.TenantID,
			Name:        r.Name,
			BaseRole:    r.BaseRole,
			IsBuiltin:   r.IsBuiltin,
			IsDefault:   r.IsDefault,
			Description: r.Description,
			Permissions: items,
		})
	}
	return result, nil
}

func (s *TenantService) CreateTenantRole(ctx context.Context, tenantID string, input SaveTenantRoleInput) (*TenantRoleResponse, error) {
	name := strings.TrimSpace(input.Name)
	if err := common.ValidateNameRunes(name, 64); err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, err.Error())
	}
	baseRole := strings.TrimSpace(input.BaseRole)
	if baseRole == "" {
		baseRole = TenantRoleNormal
	}
	if baseRole != TenantRoleAdmin && baseRole != TenantRoleNormal && baseRole != TenantRoleViewer {
		return nil, common.NewCodedError(common.CodeBadRequest, "基础角色仅支持 admin、normal 或 viewer")
	}

	var created entity.TenantRole
	err := withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		if baseRole == TenantRoleAdmin {
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
				return err
			}
		}
		var dup int64
		if err := tx.Model(&entity.TenantRole{}).
			Where("tenant_id = ? AND name_key = ?", tenantID, strings.ToLower(name)).
			Count(&dup).Error; err != nil {
			return err
		}
		if dup > 0 {
			return common.NewCodedError(common.CodeConflict, "该空间已存在同名角色")
		}
		isDefault := input.IsDefault != nil && *input.IsDefault
		if isDefault {
			if err := tx.Model(&entity.TenantRole{}).Where("tenant_id = ?", tenantID).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		created = entity.TenantRole{
			ID:          common.GenerateToken(),
			TenantID:    tenantID,
			Name:        name,
			NameKey:     strings.ToLower(name),
			BaseRole:    baseRole,
			IsBuiltin:   false,
			IsDefault:   isDefault,
			Description: strings.TrimSpace(input.Description),
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		if err := saveRolePermissions(tx, tenantID, created.ID, created.BaseRole, input.Permissions); err != nil {
			return err
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.role.created", "tenant_role", created.ID, "tenant_role", created.ID, "create", 0, 0, nil, created)
	})
	if err != nil {
		return nil, err
	}
	roles, err := s.ListTenantRoles(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		if roles[i].ID == created.ID {
			return &roles[i], nil
		}
	}
	return nil, permission.ErrResourceNotFound
}

func (s *TenantService) UpdateTenantRole(ctx context.Context, tenantID, roleID string, input SaveTenantRoleInput) (*TenantRoleResponse, error) {
	err := withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		var role entity.TenantRole
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, roleID).Take(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return permission.ErrResourceNotFound
			}
			return err
		}
		if role.BaseRole == TenantRoleAdmin {
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
				return err
			}
		}
		updates := map[string]interface{}{}
		if !role.IsBuiltin {
			name := strings.TrimSpace(input.Name)
			if name != "" {
				if err := common.ValidateNameRunes(name, 64); err != nil {
					return common.NewCodedError(common.CodeBadRequest, err.Error())
				}
				var dup int64
				if err := tx.Model(&entity.TenantRole{}).
					Where("tenant_id = ? AND name_key = ? AND id <> ?", tenantID, strings.ToLower(name), roleID).
					Count(&dup).Error; err != nil {
					return err
				}
				if dup > 0 {
					return common.NewCodedError(common.CodeConflict, "该空间已存在同名角色")
				}
				updates["name"] = name
				updates["name_key"] = strings.ToLower(name)
			}
			updates["description"] = strings.TrimSpace(input.Description)
		}
		if input.IsDefault != nil {
			if *input.IsDefault {
				if err := tx.Model(&entity.TenantRole{}).Where("tenant_id = ?", tenantID).Update("is_default", false).Error; err != nil {
					return err
				}
			}
			updates["is_default"] = *input.IsDefault
		}
		if len(updates) > 0 {
			if err := tx.Model(&entity.TenantRole{}).Where("id = ?", role.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
		if !role.IsBuiltin && len(input.Permissions) > 0 {
			if err := saveRolePermissions(tx, tenantID, role.ID, role.BaseRole, input.Permissions); err != nil {
				return err
			}
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.role.updated", "tenant_role", role.ID, "tenant_role", role.ID, "update", 0, 0, role, updates)
	})
	if err != nil {
		return nil, err
	}
	roles, err := s.ListTenantRoles(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		if roles[i].ID == roleID {
			return &roles[i], nil
		}
	}
	return nil, permission.ErrResourceNotFound
}

func (s *TenantService) DeleteTenantRole(ctx context.Context, tenantID, roleID string) error {
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		var role entity.TenantRole
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenantID, roleID).Take(&role).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return permission.ErrResourceNotFound
			}
			return err
		}
		if role.IsBuiltin {
			return common.NewCodedError(common.CodeConflict, "内置角色不可删除")
		}
		if role.BaseRole == TenantRoleAdmin {
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
				return err
			}
		}
		var bound int64
		if err := tx.Model(&entity.UserTenant{}).
			Where("tenant_id = ? AND role = ? AND status IN ?", tenantID, roleID, []string{entity.TenantMembershipStatusJoined, entity.TenantMembershipStatusInvited}).
			Count(&bound).Error; err != nil {
			return err
		}
		if bound > 0 {
			return common.NewCodedError(common.CodeConflict, "请先调整绑定该角色的成员，再删除角色")
		}
		if err := tx.Where("tenant_id = ? AND role_id = ?", tenantID, roleID).Delete(&entity.TenantRolePermission{}).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND id = ?", tenantID, roleID).Delete(&entity.TenantRole{}).Error; err != nil {
			return err
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.role.deleted", "tenant_role", role.ID, "tenant_role", role.ID, "delete", 0, 0, role, nil)
	})
}

func saveRolePermissions(tx *gorm.DB, tenantID, roleID, baseRole string, items []TenantRolePermissionItem) error {
	validFeatures := make(map[string]struct{}, len(SupportedRoleFeatures))
	for _, f := range SupportedRoleFeatures {
		validFeatures[f] = struct{}{}
	}
	for _, item := range items {
		feat := strings.TrimSpace(item.Feature)
		if _, ok := validFeatures[feat]; !ok {
			continue
		}
		// Enforce platform base_role ceiling: intersection prevents privilege escalation.
		clamped := item.ActionMask & platformFeatureCeiling(baseRole, feat)
		row := entity.TenantRolePermission{
			ID:         common.GenerateToken(),
			TenantID:   tenantID,
			RoleID:     roleID,
			Feature:    feat,
			ActionMask: clamped,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "role_id"}, {Name: "feature"}},
			DoUpdates: clause.AssignmentColumns([]string{"action_mask"}),
		}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}
