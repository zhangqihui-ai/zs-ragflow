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

type WorkspaceDepartmentItem struct {
	ID          string `json:"id" gorm:"column:id"`
	Name        string `json:"name" gorm:"column:name"`
	MemberCount int64  `json:"member_count" gorm:"column:member_count"`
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
		Select("workspace_department.id, workspace_department.name, COUNT(user_tenant.id) AS member_count").
		Joins("LEFT JOIN user_tenant ON user_tenant.workspace_department_id = workspace_department.id AND user_tenant.tenant_id = workspace_department.tenant_id AND user_tenant.status = ?", entity.TenantMembershipStatusJoined).
		Where("workspace_department.tenant_id = ?", tenantID).
		Group("workspace_department.id, workspace_department.name").
		Order("workspace_department.name, workspace_department.id").Scan(&result.Departments).Error; err != nil {
		return nil, err
	}
	err := db.Model(&entity.UserTenant{}).Where("tenant_id = ? AND status = ?", tenantID, entity.TenantMembershipStatusJoined).
		Count(&result.MemberCount).Error
	return result, err
}

func (s *TenantService) SaveWorkspaceDepartment(ctx context.Context, tenantID, departmentID, name string) (*entity.WorkspaceDepartment, error) {
	name = strings.TrimSpace(name)
	if err := common.ValidateNameRunes(name, common.TenantNameLimit); err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, err.Error())
	}
	department := &entity.WorkspaceDepartment{TenantID: tenantID, Name: name, NameKey: strings.ToLower(name)}
	err := withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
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
		if err := loadWorkspaceDepartment(tx, tenantID, departmentID); err != nil {
			return err
		}
		department.ID = departmentID
		return tx.Model(department).Where("tenant_id = ?", tenantID).
			Updates(map[string]interface{}{"name": name, "name_key": department.NameKey}).Error
	})
	if dao.IsDuplicateKeyErr(err) {
		return nil, common.NewCodedError(common.CodeConflict, "该团队空间已存在同名部门")
	}
	return department, err
}

func (s *TenantService) DeleteWorkspaceDepartment(ctx context.Context, tenantID, departmentID string) error {
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		if err := loadWorkspaceDepartment(tx, tenantID, departmentID); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&entity.UserTenant{}).
			Where("tenant_id = ? AND workspace_department_id = ? AND status = ?", tenantID, departmentID, entity.TenantMembershipStatusJoined).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return common.NewCodedError(common.CodeConflict, "请先转移该部门的成员")
		}
		return tx.Where("tenant_id = ? AND id = ?", tenantID, departmentID).Delete(&entity.WorkspaceDepartment{}).Error
	})
}

func (s *TenantService) AssignWorkspaceDepartment(ctx context.Context, tenantID string, departmentID *string, userIDs []string) error {
	if len(userIDs) == 0 || len(userIDs) > 100 {
		return common.NewCodedError(common.CodeBadRequest, "请选择 1 至 100 位正式成员")
	}
	unique := make(map[string]struct{}, len(userIDs))
	for _, id := range userIDs {
		if id == "" {
			return common.NewCodedError(common.CodeBadRequest, "成员 ID 不能为空")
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
		ids := make([]string, 0, len(memberships))
		for _, member := range memberships {
			ids = append(ids, member.ID)
		}
		return tx.Model(&entity.UserTenant{}).Where("tenant_id = ? AND id IN ?", tenantID, ids).
			Update("workspace_department_id", departmentID).Error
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

func (s *TenantService) ListWorkspaceMembers(ctx context.Context, tenantID, keywords, departmentID string, page, size int) ([]*TenantMemberResponse, int64, error) {
	tenant, err := dao.NewTenantDAO().GetByID(ctx, dao.DB, tenantID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !tenant.SharesResources()) {
		return nil, 0, permission.ErrResourceNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if tenant.WorkspaceType != entity.WorkspaceEnterprise && departmentID != "" {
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
	rows, total, err := s.userTenantDAO.ListWorkspaceMembers(ctx, dao.DB, tenantID, statuses, strings.TrimSpace(keywords), departmentID, page, size)
	if err != nil {
		return nil, 0, err
	}
	members := make([]*TenantMemberResponse, 0, len(rows))
	for _, row := range rows {
		members = append(members, tenantMemberFromRow(row))
	}
	return members, total, nil
}
