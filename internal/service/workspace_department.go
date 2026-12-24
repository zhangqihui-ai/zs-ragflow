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
	"time"
	"unicode/utf8"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type WorkspaceDepartmentItem struct {
	Mine        bool    `json:"mine"`
	ParentID    *string `json:"parent_id"`
	Path        string  `json:"path"`
	Depth       int     `json:"depth"`
	Description string  `json:"description"`
	ID          string  `json:"id" gorm:"column:id"`
	Name        string  `json:"name" gorm:"column:name"`
	MemberCount int64   `json:"member_count" gorm:"column:member_count"`
}

type WorkspaceDepartments struct {
	PrimaryDepartmentID string                    `json:"primary_department_id,omitempty"`
	Departments         []WorkspaceDepartmentItem `json:"departments"`
	MemberCount         int64                     `json:"member_count"`
}

func (s *TenantService) ListWorkspaceDepartments(ctx context.Context, tenantID string) (*WorkspaceDepartments, error) {
	if err := checkWorkspaceDepartmentAccess(ctx, tenantID); err != nil {
		return nil, err
	}
	result := &WorkspaceDepartments{Departments: []WorkspaceDepartmentItem{}}
	db := dao.DB.WithContext(ctx)

	var departments []entity.WorkspaceDepartment
	if err := db.Where("tenant_id = ?", tenantID).
		Order("depth, name, id").
		Find(&departments).Error; err != nil {
		return nil, err
	}

	// Build unique member sets per department, then aggregate up ancestor paths
	// so members belonging to multiple sibling sub-departments are never double-counted.
	directMembers := make(map[string]map[string]struct{}, len(departments))
	addDirect := func(deptID, userID string) {
		if deptID == "" || userID == "" {
			return
		}
		set, ok := directMembers[deptID]
		if !ok {
			set = make(map[string]struct{})
			directMembers[deptID] = set
		}
		set[userID] = struct{}{}
	}

	if db.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
		var rows []struct {
			DepartmentID string `gorm:"column:department_id"`
			UserID       string `gorm:"column:user_id"`
		}
		if err := db.Table("workspace_department_member").
			Select("workspace_department_member.department_id, workspace_department_member.user_id").
			Joins("JOIN user_tenant ON user_tenant.tenant_id = workspace_department_member.tenant_id AND user_tenant.user_id = workspace_department_member.user_id AND user_tenant.status = ?", entity.TenantMembershipStatusJoined).
			Where("workspace_department_member.tenant_id = ?", tenantID).
			Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			addDirect(r.DepartmentID, r.UserID)
		}
	}
	// Also include legacy single-column links in case any row hasn't been backfilled yet.
	var legacyRows []struct {
		DepartmentID string `gorm:"column:workspace_department_id"`
		UserID       string `gorm:"column:user_id"`
	}
	if err := db.Model(&entity.UserTenant{}).
		Select("workspace_department_id, user_id").
		Where("tenant_id = ? AND status = ? AND workspace_department_id IS NOT NULL AND workspace_department_id <> ''", tenantID, entity.TenantMembershipStatusJoined).
		Scan(&legacyRows).Error; err != nil {
		return nil, err
	}
	for _, r := range legacyRows {
		if r.UserID == permission.UserIDFromContext(ctx) {
			result.PrimaryDepartmentID = r.DepartmentID
		}
		addDirect(r.DepartmentID, r.UserID)
	}

	aggMembers := make(map[string]map[string]struct{}, len(departments))
	for _, dept := range departments {
		users := directMembers[dept.ID]
		if len(users) == 0 {
			continue
		}
		ancestors := departmentPathIDs(dept.Path, dept.ID)
		for _, ancID := range ancestors {
			set, ok := aggMembers[ancID]
			if !ok {
				set = make(map[string]struct{})
				aggMembers[ancID] = set
			}
			for uid := range users {
				set[uid] = struct{}{}
			}
		}
	}

	result.Departments = make([]WorkspaceDepartmentItem, 0, len(departments))
	for _, dept := range departments {
		depth := dept.Depth
		if depth <= 0 {
			depth = 1
		}
		path := dept.Path
		if path == "" {
			path = "/" + dept.ID + "/"
		}
		_, mine := directMembers[dept.ID][permission.UserIDFromContext(ctx)]
		result.Departments = append(result.Departments, WorkspaceDepartmentItem{
			Mine:        mine,
			ID:          dept.ID,
			Name:        dept.Name,
			ParentID:    dept.ParentID,
			Path:        path,
			Depth:       depth,
			Description: dept.Description,
			MemberCount: int64(len(aggMembers[dept.ID])),
		})
	}

	err := db.Model(&entity.UserTenant{}).
		Where("tenant_id = ? AND status = ?", tenantID, entity.TenantMembershipStatusJoined).
		Count(&result.MemberCount).Error
	return result, err
}

func departmentPathIDs(path, fallbackID string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		if fallbackID == "" {
			return nil
		}
		return []string{fallbackID}
	}
	parts := strings.Split(trimmed, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 && fallbackID != "" {
		return []string{fallbackID}
	}
	return out
}

type DepartmentInput struct {
	Name        string  `json:"name" binding:"required"`
	ParentID    *string `json:"parent_id"`
	Kind        *string `json:"kind"`
	Description *string `json:"description"`
}

func (s *TenantService) SaveWorkspaceDepartment(ctx context.Context, tenantID, departmentID string, input DepartmentInput) (*entity.WorkspaceDepartment, error) {
	name := strings.TrimSpace(input.Name)
	if err := common.ValidateNameRunes(name, common.TenantNameLimit); err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, err.Error())
	}
	if input.Kind != nil && *input.Kind != entity.DepartmentKindDepartment {
		return nil, common.NewCodedError(common.CodeBadRequest, "仅支持部门")
	}
	department := &entity.WorkspaceDepartment{
		TenantID: tenantID,
		Name:     name,
		NameKey:  strings.ToLower(name),
		Kind:     entity.DepartmentKindDepartment,
		Depth:    1,
	}
	err := withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		var current entity.WorkspaceDepartment
		var oldPath string
		var oldDepth int
		if departmentID != "" {
			if err := tx.Where("tenant_id = ? AND id = ?", tenantID, departmentID).Take(&current).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return permission.ErrResourceNotFound
				}
				return err
			}
			department.Description = current.Description
			department.ParentID = current.ParentID
			oldPath = current.Path
			if oldPath == "" {
				oldPath = "/" + current.ID + "/"
			}
			oldDepth = current.Depth
			if oldDepth <= 0 {
				oldDepth = 1
			}
			department.Path = oldPath
			department.Depth = oldDepth
		}

		if input.Description != nil {
			department.Description = strings.TrimSpace(*input.Description)
			if utf8.RuneCountInString(department.Description) > 512 {
				return common.NewCodedError(common.CodeBadRequest, "部门描述最多 512 个字符")
			}
		}

		parentChanged := false
		var parentDept *entity.WorkspaceDepartment
		if input.ParentID != nil {
			newParentID := strings.TrimSpace(*input.ParentID)
			oldParentID := ""
			if current.ParentID != nil {
				oldParentID = *current.ParentID
			}
			if departmentID == "" || newParentID != oldParentID {
				parentChanged = true
			}
			department.ParentID = nil
			if newParentID != "" {
				if newParentID == departmentID {
					return common.NewCodedError(common.CodeBadRequest, "不能将部门移动到自身下")
				}
				var parent entity.WorkspaceDepartment
				if err := tx.Where("tenant_id = ? AND id = ?", tenantID, newParentID).Take(&parent).Error; err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return common.NewCodedError(common.CodeBadRequest, "请选择本空间内的上级部门")
					}
					return err
				}
				if parent.Path == "" {
					parent.Path = "/" + parent.ID + "/"
				}
				if parent.Depth <= 0 {
					parent.Depth = 1
				}
				if departmentID != "" && strings.HasPrefix(parent.Path, oldPath) {
					return common.NewCodedError(common.CodeBadRequest, "不能将部门移动到其子部门下")
				}
				if parent.Depth >= entity.MaxWorkspaceDepartmentDepth {
					return common.NewCodedError(common.CodeBadRequest, "部门层级最多支持 8 级")
				}
				parentDept = &parent
				department.ParentID = &newParentID
			}
		}

		var existing int64
		if err := tx.Model(&entity.WorkspaceDepartment{}).
			Where("tenant_id = ? AND name_key = ? AND id <> ?", tenantID, department.NameKey, departmentID).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return common.NewCodedError(common.CodeConflict, "该企业空间已存在同名部门")
		}

		if departmentID == "" {
			department.ID = common.GenerateToken()
			if parentDept != nil {
				department.Path = parentDept.Path + department.ID + "/"
				department.Depth = parentDept.Depth + 1
			} else {
				department.Path = "/" + department.ID + "/"
				department.Depth = 1
			}
			return tx.Create(department).Error
		}

		department.ID = departmentID
		newPath := oldPath
		newDepth := oldDepth
		if parentChanged {
			if parentDept != nil {
				newPath = parentDept.Path + department.ID + "/"
				newDepth = parentDept.Depth + 1
			} else {
				newPath = "/" + department.ID + "/"
				newDepth = 1
			}
			// Verify moving this subtree does not exceed MaxWorkspaceDepartmentDepth.
			var descendants []entity.WorkspaceDepartment
			if err := tx.Where("tenant_id = ? AND path LIKE ? AND id <> ?", tenantID, oldPath+"%", department.ID).
				Find(&descendants).Error; err != nil {
				return err
			}
			depthDelta := newDepth - oldDepth
			for _, desc := range descendants {
				descDepth := desc.Depth
				if descDepth <= 0 {
					descDepth = oldDepth + 1
				}
				if descDepth+depthDelta > entity.MaxWorkspaceDepartmentDepth {
					return common.NewCodedError(common.CodeBadRequest, "移动后子部门层级将超过最大限制（8 级）")
				}
			}
			for _, desc := range descendants {
				updatedPath := newPath + strings.TrimPrefix(desc.Path, oldPath)
				updatedDepth := desc.Depth + depthDelta
				if err := tx.Model(&entity.WorkspaceDepartment{}).
					Where("tenant_id = ? AND id = ?", tenantID, desc.ID).
					Updates(map[string]interface{}{"path": updatedPath, "depth": updatedDepth}).Error; err != nil {
					return err
				}
			}
		}
		department.Path = newPath
		department.Depth = newDepth

		return tx.Model(&entity.WorkspaceDepartment{}).
			Where("tenant_id = ? AND id = ?", tenantID, department.ID).
			Updates(map[string]interface{}{
				"name":        name,
				"name_key":    department.NameKey,
				"kind":        department.Kind,
				"description": department.Description,
				"parent_id":   department.ParentID,
				"path":        department.Path,
				"depth":       department.Depth,
			}).Error
	})
	if dao.IsDuplicateKeyErr(err) {
		return nil, common.NewCodedError(common.CodeConflict, "该企业空间已存在同名部门")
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
		if tx.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
			var activeCount int64
			if err := tx.Table("workspace_department_member").
				Joins("JOIN user_tenant ON user_tenant.tenant_id = workspace_department_member.tenant_id AND user_tenant.user_id = workspace_department_member.user_id AND user_tenant.status = ?", entity.TenantMembershipStatusJoined).
				Where("workspace_department_member.tenant_id = ? AND workspace_department_member.department_id = ?", tenantID, departmentID).
				Count(&activeCount).Error; err != nil {
				return err
			}
			if activeCount > 0 {
				return common.NewCodedError(common.CodeConflict, "请先转移该部门的成员")
			}
			if err := tx.Where("tenant_id = ? AND department_id = ?", tenantID, departmentID).
				Delete(&entity.WorkspaceDepartmentMember{}).Error; err != nil {
				return err
			}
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
		var links int64
		var revokedGrants int64
		if tx.Migrator().HasTable(&entity.ResourceGrant{}) {
			if err := tx.Model(&entity.ResourceGrant{}).Where("tenant_id=? AND subject_type=? AND subject_id=? AND (expires_at IS NULL OR expires_at > ?) AND (resource_kind <> ? OR EXISTS (SELECT 1 FROM knowledgebase k WHERE k.id=resource_grant.resource_id AND k.status=?))", tenantID, entity.GrantSubjectDepartment, departmentID, time.Now().UnixMilli(), permission.ResourceKindDataset, entity.StatusValid).Count(&links).Error; err != nil {
				return err
			}
			if links > 0 {
				return common.NewCodedError(common.CodeConflict, "请先解除部门资源共享")
			}
			res := tx.Where("tenant_id = ? AND subject_type = ? AND subject_id = ?",
				tenantID, entity.GrantSubjectDepartment, departmentID).
				Delete(&entity.ResourceGrant{})
			if res.Error != nil {
				return res.Error
			}
			revokedGrants = res.RowsAffected
		}
		if err := tx.Where("tenant_id = ? AND id = ?", tenantID, departmentID).Delete(&entity.WorkspaceDepartment{}).Error; err != nil {
			return err
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "department.deleted", "department", departmentID, "department", departmentID, "delete", 0, 0,
			map[string]interface{}{"department_id": departmentID},
			map[string]interface{}{"revoked_grant_count": revokedGrants})
	})
}

func withDepartmentMembers(ctx context.Context, tenantID string, userIDs []string, apply func(*gorm.DB, []entity.UserTenant) error) error {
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
		var memberships []entity.UserTenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "user_id", "workspace_department_id").
			Where("tenant_id = ? AND user_id IN ? AND status = ?", tenantID, userIDs, entity.TenantMembershipStatusJoined).
			Order("id").Find(&memberships).Error; err != nil {
			return err
		}
		if len(memberships) != len(unique) {
			return common.NewCodedError(common.CodeConflict, "只能分配当前团队的正式成员")
		}
		return apply(tx, memberships)
	})
}

func (s *TenantService) SetMemberDepartments(ctx context.Context, tenantID string, userIDs, departmentIDs []string) error {
	return withDepartmentMembers(ctx, tenantID, userIDs, func(tx *gorm.DB, _ []entity.UserTenant) error {
		var primary *string
		if len(departmentIDs) > 0 {
			var count int64
			if err := tx.Model(&entity.WorkspaceDepartment{}).Where("tenant_id = ? AND id IN ?", tenantID, departmentIDs).Count(&count).Error; err != nil {
				return err
			}
			if count != int64(len(departmentIDs)) {
				return common.NewCodedError(common.CodeBadRequest, "请选择当前企业内不重复的部门")
			}
			primary = &departmentIDs[0]
		}
		if err := tx.Where("tenant_id = ? AND user_id IN ?", tenantID, userIDs).Delete(&entity.WorkspaceDepartmentMember{}).Error; err != nil {
			return err
		}
		for _, uid := range userIDs {
			links := make([]entity.WorkspaceDepartmentMember, 0, len(departmentIDs))
			for i, id := range departmentIDs {
				links = append(links, entity.WorkspaceDepartmentMember{ID: common.GenerateToken(), TenantID: tenantID, UserID: uid, DepartmentID: id, IsPrimary: i == 0})
			}
			if len(links) > 0 {
				if err := tx.CreateInBatches(&links, 100).Error; err != nil {
					return err
				}
			}
		}
		return tx.Model(&entity.UserTenant{}).Where("tenant_id = ? AND user_id IN ?", tenantID, userIDs).Update("workspace_department_id", primary).Error
	})
}

func (s *TenantService) AssignWorkspaceDepartment(ctx context.Context, tenantID string, departmentID *string, addIDs, removeIDs []string) error {
	if len(removeIDs) > 0 && departmentID == nil {
		return common.NewCodedError(common.CodeBadRequest, "请指定要移出成员的部门")
	}
	userIDs := slices.Concat(addIDs, removeIDs)
	return withDepartmentMembers(ctx, tenantID, userIDs, func(tx *gorm.DB, memberships []entity.UserTenant) error {
		if departmentID != nil {
			if err := loadWorkspaceDepartment(tx, tenantID, *departmentID); err != nil {
				return err
			}
		}
		membershipByUser := make(map[string]entity.UserTenant, len(memberships))
		for _, m := range memberships {
			membershipByUser[m.UserID] = m
		}

		hasJoinTable := tx.Migrator().HasTable(&entity.WorkspaceDepartmentMember{})

		if departmentID == nil {
			// Clear all department memberships for addIDs.
			if hasJoinTable {
				if err := tx.Where("tenant_id = ? AND user_id IN ?", tenantID, addIDs).
					Delete(&entity.WorkspaceDepartmentMember{}).Error; err != nil {
					return err
				}
			}
			return tx.Model(&entity.UserTenant{}).
				Where("tenant_id = ? AND user_id IN ?", tenantID, addIDs).
				Update("workspace_department_id", nil).Error
		}

		if len(removeIDs) > 0 {
			for _, uid := range removeIDs {
				var removed int64
				if hasJoinTable {
					res := tx.Where("tenant_id = ? AND department_id = ? AND user_id = ?", tenantID, *departmentID, uid).
						Delete(&entity.WorkspaceDepartmentMember{})
					if res.Error != nil {
						return res.Error
					}
					removed += res.RowsAffected
				}
				m := membershipByUser[uid]
				legacyMatch := m.WorkspaceDepartmentID != nil && *m.WorkspaceDepartmentID == *departmentID
				if removed == 0 && !legacyMatch {
					return common.NewCodedError(common.CodeConflict, "成员所属部门已变化，请刷新重试")
				}
				if legacyMatch {
					var nextDept *string
					if hasJoinTable {
						var remaining entity.WorkspaceDepartmentMember
						if err := tx.Where("tenant_id = ? AND user_id = ?", tenantID, uid).
							Order("is_primary DESC, id ASC").Limit(1).Find(&remaining).Error; err != nil {
							return err
						}
						if remaining.DepartmentID != "" {
							nextDept = &remaining.DepartmentID
						}
					}
					if err := tx.Model(&entity.UserTenant{}).Where("id = ?", m.ID).
						Update("workspace_department_id", nextDept).Error; err != nil {
						return err
					}
				}
			}
		}

		if len(addIDs) == 0 {
			return nil
		}

		for _, uid := range addIDs {
			m := membershipByUser[uid]
			if hasJoinTable {
				link := entity.WorkspaceDepartmentMember{
					ID:           common.GenerateToken(),
					TenantID:     tenantID,
					DepartmentID: *departmentID,
					UserID:       uid,
					IsPrimary:    m.WorkspaceDepartmentID == nil || *m.WorkspaceDepartmentID == "",
				}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error; err != nil {
					return err
				}
			}
			if m.WorkspaceDepartmentID == nil || *m.WorkspaceDepartmentID == "" {
				if err := tx.Model(&entity.UserTenant{}).Where("id = ?", m.ID).
					Update("workspace_department_id", *departmentID).Error; err != nil {
					return err
				}
			}
		}
		return nil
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
	if filter.Role != "" {
		resolvedFilterRole, _, err := resolveAssignableWorkspaceRole(dao.DB.WithContext(ctx), tenantID, filter.Role, true)
		if err != nil {
			return nil, 0, common.NewCodedError(common.CodeBadRequest, "角色无效")
		}
		filter.Role = resolvedFilterRole
	}
	rows, total, err := s.userTenantDAO.ListWorkspaceMembers(ctx, dao.DB, tenantID, statuses, strings.TrimSpace(filter.Keywords), filter.DepartmentID, filter.Role, page, size)
	if err != nil {
		return nil, 0, err
	}

	userIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		userIDs = append(userIDs, row.UserID)
	}
	deptIDsByUser := make(map[string][]string, len(userIDs))
	if len(userIDs) > 0 && dao.DB.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
		var links []entity.WorkspaceDepartmentMember
		if err := dao.DB.WithContext(ctx).
			Select("user_id", "department_id").
			Where("tenant_id = ? AND user_id IN ?", tenantID, userIDs).
			Order("is_primary DESC, department_id ASC").
			Find(&links).Error; err != nil {
			return nil, 0, err
		}
		for _, l := range links {
			deptIDsByUser[l.UserID] = append(deptIDsByUser[l.UserID], l.DepartmentID)
		}
	}

	rolesByID := make(map[string]entity.TenantRole)
	if len(rows) > 0 && dao.DB.Migrator().HasTable(&entity.TenantRole{}) {
		var customRoles []entity.TenantRole
		if err := dao.DB.WithContext(ctx).
			Select("id", "name", "base_role").
			Where("tenant_id = ?", tenantID).
			Find(&customRoles).Error; err != nil {
			return nil, 0, err
		}
		for _, tr := range customRoles {
			rolesByID[tr.ID] = tr
		}
	}

	members := make([]*TenantMemberResponse, 0, len(rows))
	for _, row := range rows {
		member := tenantMemberFromRow(row)
		member.IsSelf = row.UserID == permission.UserIDFromContext(ctx)
		if tr, ok := rolesByID[member.Role]; ok {
			member.RoleName = tr.Name
			member.BaseRole = tr.BaseRole
		} else {
			member.BaseRole = member.Role
		}
		if ids := deptIDsByUser[row.UserID]; len(ids) > 0 {
			member.DepartmentIDs = ids
			if member.DepartmentID == nil {
				primary := ids[0]
				member.DepartmentID = &primary
			}
		} else if member.DepartmentID != nil && *member.DepartmentID != "" {
			member.DepartmentIDs = []string{*member.DepartmentID}
		}
		members = append(members, member)
	}
	return members, total, nil
}
