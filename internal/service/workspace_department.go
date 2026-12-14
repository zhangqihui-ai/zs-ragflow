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
	"slices"
	"strings"
	"unicode/utf8"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type WorkspaceDepartmentItem struct {
	ParentID    *string `json:"parent_id"`
	Description string  `json:"description"`
	ID          string  `json:"id" gorm:"column:id"`
	Name        string  `json:"name" gorm:"column:name"`
	MemberCount int64   `json:"member_count" gorm:"column:member_count"`
}

type WorkspaceDepartments struct {
	Departments []WorkspaceDepartmentItem `json:"departments"`
	MemberCount int64                     `json:"member_count"`
}

func (s *TenantService) ListWorkspaceDepartments(ctx context.Context, tenantID string) (*WorkspaceDepartments, error) {
	if err := checkWorkspaceDepartmentAccess(ctx, tenantID); err != nil {
		return nil, err
	}
	result := &WorkspaceDepartments{Departments: []WorkspaceDepartmentItem{}}
	db := dao.DB.WithContext(ctx)
	if err := db.Model(&entity.WorkspaceDepartment{}).
		Select("workspace_department.id, workspace_department.name, workspace_department.parent_id, workspace_department.description, COUNT(user_tenant.id) AS member_count").
		Joins("LEFT JOIN user_tenant ON user_tenant.workspace_department_id = workspace_department.id AND user_tenant.tenant_id = workspace_department.tenant_id AND user_tenant.status = ?", entity.TenantMembershipStatusJoined).
		Where("workspace_department.tenant_id = ?", tenantID).
		Group("workspace_department.id, workspace_department.name, workspace_department.parent_id, workspace_department.description").
		Order("workspace_department.name, workspace_department.id").Scan(&result.Departments).Error; err != nil {
		return nil, err
	}
	childCounts := make(map[string]int64)
	for _, department := range result.Departments {
		if department.ParentID != nil {
			childCounts[*department.ParentID] += department.MemberCount
		}
	}
	for i := range result.Departments {
		result.Departments[i].MemberCount += childCounts[result.Departments[i].ID]
	}
	err := db.Model(&entity.UserTenant{}).Where("tenant_id = ? AND status = ?", tenantID, entity.TenantMembershipStatusJoined).
		Count(&result.MemberCount).Error
	return result, err
}

type DepartmentInput struct {
	Name        string  `json:"name" binding:"required"`
	ParentID    *string `json:"parent_id"`
	Description *string `json:"description"`
}

func (s *TenantService) SaveWorkspaceDepartment(ctx context.Context, tenantID, departmentID string, input DepartmentInput) (*entity.WorkspaceDepartment, error) {
	name := strings.TrimSpace(input.Name)
	if err := common.ValidateNameRunes(name, common.TenantNameLimit); err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, err.Error())
	}
	department := &entity.WorkspaceDepartment{TenantID: tenantID, Name: name, NameKey: strings.ToLower(name)}
	err := withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		if departmentID != "" {
			var current entity.WorkspaceDepartment
			if err := tx.Where("tenant_id = ? AND id = ?", tenantID, departmentID).Take(&current).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return permission.ErrResourceNotFound
				}
				return err
			}
			department.Description, department.ParentID = current.Description, current.ParentID
		}
		if input.Description != nil {
			department.Description = strings.TrimSpace(*input.Description)
			if utf8.RuneCountInString(department.Description) > 512 {
				return common.NewCodedError(common.CodeBadRequest, "部门描述最多 512 个字符")
			}
		}
		if input.ParentID != nil {
			department.ParentID = nil
			if parent := strings.TrimSpace(*input.ParentID); parent != "" {
				var parents int64
				if err := tx.Model(&entity.WorkspaceDepartment{}).Where("tenant_id = ? AND id = ? AND parent_id IS NULL", tenantID, parent).Count(&parents).Error; err != nil {
					return err
				}
				if parents != 1 || parent == departmentID {
					return common.NewCodedError(common.CodeBadRequest, "请选择本空间内的其他一级部门")
				}
				if departmentID != "" {
					if err := requireNoSubdepartments(tx, tenantID, departmentID); err != nil {
						return err
					}
				}
				department.ParentID = &parent
			}
		}
		var existing int64
		if err := tx.Model(&entity.WorkspaceDepartment{}).
			Where("tenant_id = ? AND name_key = ? AND id <> ?", tenantID, department.NameKey, departmentID).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return common.NewCodedError(common.CodeConflict, "该团队空间已存在同名部门")
		}
		if departmentID == "" {
			department.ID = common.GenerateToken()
			return tx.Create(department).Error
		}
		department.ID = departmentID
		return tx.Model(department).Where("tenant_id = ?", tenantID).
			Updates(map[string]interface{}{"name": name, "name_key": department.NameKey, "description": department.Description, "parent_id": department.ParentID}).Error
	})
	if dao.IsDuplicateKeyErr(err) {
		return nil, common.NewCodedError(common.CodeConflict, "该团队空间已存在同名部门")
	}
	return department, err
}

func requireNoSubdepartments(tx *gorm.DB, tenantID, departmentID string) error {
	var children int64
	if err := tx.Model(&entity.WorkspaceDepartment{}).Where("tenant_id = ? AND parent_id = ?", tenantID, departmentID).Count(&children).Error; err != nil {
		return err
	}
	if children > 0 {
		return common.NewCodedError(common.CodeConflict, "请先移动或删除子部门")
	}
	return nil
}

func (s *TenantService) DeleteWorkspaceDepartment(ctx context.Context, tenantID, departmentID string) error {
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		if err := loadWorkspaceDepartment(tx, tenantID, departmentID); err != nil {
			return err
		}
		if err := requireNoSubdepartments(tx, tenantID, departmentID); err != nil {
			return err
		}
		var linked []entity.UserTenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "status").Where("tenant_id = ? AND workspace_department_id = ?", tenantID, departmentID).Find(&linked).Error; err != nil {
			return err
		}
		for _, member := range linked {
			if tenantMembershipStatus(member.Status) == entity.TenantMembershipStatusJoined {
				return common.NewCodedError(common.CodeConflict, "请先转移该部门的成员")
			}
		}
		if err := tx.Model(&entity.UserTenant{}).Where("tenant_id = ? AND workspace_department_id = ?", tenantID, departmentID).Update("workspace_department_id", nil).Error; err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND id = ?", tenantID, departmentID).Delete(&entity.WorkspaceDepartment{}).Error
	})
}

func (s *TenantService) AssignWorkspaceDepartment(ctx context.Context, tenantID string, departmentID *string, addIDs, removeIDs []string) error {
	if len(removeIDs) > 0 && departmentID == nil {
		return common.NewCodedError(common.CodeBadRequest, "请指定要移出成员的部门")
	}
	userIDs := slices.Concat(addIDs, removeIDs)
	if len(userIDs) == 0 || len(userIDs) > 100 {
		return common.NewCodedError(common.CodeBadRequest, "请选择 1 至 100 位正式成员")
	}
	unique := make(map[string]struct{}, len(userIDs))
	for _, id := range userIDs {
		if id == "" {
			return common.NewCodedError(common.CodeBadRequest, "成员 ID 不能为空")
		}
		if _, ok := unique[id]; ok {
			return common.NewCodedError(common.CodeBadRequest, "成员重复")
		}
		unique[id] = struct{}{}
	}
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		if departmentID != nil {
			if err := loadWorkspaceDepartment(tx, tenantID, *departmentID); err != nil {
				return err
			}
		}
		var memberships []entity.UserTenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("tenant_id = ? AND user_id IN ? AND status = ?", tenantID, userIDs, entity.TenantMembershipStatusJoined).
			Order("id").Find(&memberships).Error; err != nil {
			return err
		}
		if len(memberships) != len(unique) {
			return common.NewCodedError(common.CodeConflict, "只能分配当前团队的正式成员")
		}
		if len(removeIDs) > 0 {
			result := tx.Model(&entity.UserTenant{}).Where("tenant_id = ? AND user_id IN ? AND workspace_department_id = ?", tenantID, removeIDs, *departmentID).Update("workspace_department_id", nil)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(removeIDs)) {
				return common.NewCodedError(common.CodeConflict, "成员所属部门已变化，请刷新重试")
			}
		}
		if len(addIDs) == 0 {
			return nil
		}
		return tx.Model(&entity.UserTenant{}).Where("tenant_id = ? AND user_id IN ?", tenantID, addIDs).Update("workspace_department_id", departmentID).Error
	})
}

func checkWorkspaceDepartmentAccess(ctx context.Context, tenantID string) error {
	tenant, err := dao.NewTenantDAO().GetByID(ctx, dao.DB, tenantID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && tenant.WorkspaceType != entity.WorkspaceEnterprise) {
		return permission.ErrResourceNotFound
	}
	if err != nil {
		return err
	}
	return permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantMember)
}

func loadWorkspaceDepartment(tx *gorm.DB, tenantID, departmentID string) error {
	var department entity.WorkspaceDepartment
	err := tx.Select("id").Where("tenant_id = ? AND id = ?", tenantID, departmentID).Take(&department).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return permission.ErrResourceNotFound
	}
	return err
}

type WorkspaceMemberFilter struct {
	Keywords, DepartmentID, Role, Status string
}

func (s *TenantService) ListWorkspaceMembers(ctx context.Context, tenantID string, filter WorkspaceMemberFilter, page, size int) ([]*TenantMemberResponse, int64, error) {
	tenant, err := dao.NewTenantDAO().GetByID(ctx, dao.DB, tenantID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !tenant.SharesResources()) {
		return nil, 0, permission.ErrResourceNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if tenant.WorkspaceType != entity.WorkspaceEnterprise && filter.DepartmentID != "" {
		return nil, 0, permission.ErrResourceNotFound
	}
	checker := permission.NewDatabaseChecker(dao.DB)
	if err := checker.CheckTenant(ctx, tenantID, permission.TenantMember); err != nil {
		return nil, 0, err
	}
	statuses := []string{entity.TenantMembershipStatusJoined}
	if err := checker.CheckTenant(ctx, tenantID, permission.TenantAdmin); err == nil {
		statuses = append(statuses, entity.TenantMembershipStatusInvited, entity.TenantMembershipStatusRequested)
	} else if !errors.Is(err, permission.ErrMembershipNotFound) && !errors.Is(err, permission.ErrPermissionDenied) {
		return nil, 0, err
	}
	if filter.Status != "" {
		if !slices.Contains(statuses, filter.Status) {
			return nil, 0, common.NewCodedError(common.CodeBadRequest, "成员状态不可用")
		}
		statuses = []string{filter.Status}
	}
	if filter.Role == "editor" {
		filter.Role = TenantRoleNormal
	}
	if filter.Role != "" && filter.Role != TenantRoleViewer && filter.Role != TenantRoleOwner && filter.Role != TenantRoleNormal && filter.Role != TenantRoleAdmin {
		return nil, 0, common.NewCodedError(common.CodeBadRequest, "角色无效")
	}
	rows, total, err := s.userTenantDAO.ListWorkspaceMembers(ctx, dao.DB, tenantID, statuses, strings.TrimSpace(filter.Keywords), filter.DepartmentID, filter.Role, page, size)
	if err != nil {
		return nil, 0, err
	}
	members := make([]*TenantMemberResponse, 0, len(rows))
	for _, row := range rows {
		member := tenantMemberFromRow(row)
		member.IsSelf = row.UserID == permission.UserIDFromContext(ctx)
		members = append(members, member)
	}
	return members, total, nil
}
