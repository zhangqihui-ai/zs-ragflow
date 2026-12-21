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

package dao

import (
	"context"
	"fmt"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// Mirrors permission.ResourcePermissionWrite and permission.ResourcePermissionOwner
	// without introducing a dao -> permission import cycle.
	backfillResourcePermissionWrite int32 = 1 << 1
	backfillResourcePermissionOwner int32 = 1 << 3
)

// MigrateEnterprisePermissions is exported for tests and runs idempotent
// enterprise permission backfills (org-tree paths, multi-department links,
// built-in tenant roles, and dataset ACL grants).
func MigrateEnterprisePermissions(ctx context.Context, db *gorm.DB) error {
	return migrateEnterprisePermissions(ctx, db)
}

func migrateEnterprisePermissions(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if err := backfillWorkspaceDepartmentPaths(ctx, db); err != nil {
		return fmt.Errorf("backfill workspace department paths: %w", err)
	}
	if err := backfillWorkspaceDepartmentMembers(ctx, db); err != nil {
		return fmt.Errorf("backfill workspace department members: %w", err)
	}
	if err := backfillBuiltinTenantRoles(ctx, db); err != nil {
		return fmt.Errorf("backfill builtin tenant roles: %w", err)
	}
	if err := backfillDatasetResourceGrants(ctx, db); err != nil {
		return fmt.Errorf("backfill dataset resource grants: %w", err)
	}
	return nil
}

func backfillWorkspaceDepartmentPaths(ctx context.Context, db *gorm.DB) error {
	if !db.Migrator().HasTable(&entity.WorkspaceDepartment{}) {
		return nil
	}
	var departments []entity.WorkspaceDepartment
	if err := db.WithContext(ctx).Order("tenant_id, id").Find(&departments).Error; err != nil {
		return err
	}
	if len(departments) == 0 {
		return nil
	}

	byID := make(map[string]*entity.WorkspaceDepartment, len(departments))
	children := make(map[string][]*entity.WorkspaceDepartment)
	var roots []*entity.WorkspaceDepartment
	for i := range departments {
		d := &departments[i]
		byID[d.ID] = d
	}
	for i := range departments {
		d := &departments[i]
		if d.ParentID == nil || *d.ParentID == "" {
			roots = append(roots, d)
			continue
		}
		if parent, ok := byID[*d.ParentID]; ok && parent.TenantID == d.TenantID {
			children[parent.ID] = append(children[parent.ID], d)
		} else {
			roots = append(roots, d)
		}
	}

	type node struct {
		dept  *entity.WorkspaceDepartment
		path  string
		depth int
	}
	queue := make([]node, 0, len(departments))
	visited := make(map[string]struct{}, len(departments))
	for _, root := range roots {
		queue = append(queue, node{dept: root, path: "/" + root.ID + "/", depth: 1})
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if _, seen := visited[cur.dept.ID]; seen {
			continue
		}
		visited[cur.dept.ID] = struct{}{}

		kind := cur.dept.Kind
		if kind == "" {
			kind = entity.DepartmentKindDepartment
		}
		if cur.dept.Path != cur.path || cur.dept.Depth != cur.depth || cur.dept.Kind != kind {
			if err := db.WithContext(ctx).Model(&entity.WorkspaceDepartment{}).
				Where("id = ?", cur.dept.ID).
				Updates(map[string]interface{}{
					"path":  cur.path,
					"depth": cur.depth,
					"kind":  kind,
				}).Error; err != nil {
				return err
			}
		}
		for _, child := range children[cur.dept.ID] {
			queue = append(queue, node{
				dept:  child,
				path:  cur.path + child.ID + "/",
				depth: cur.depth + 1,
			})
		}
	}
	return nil
}

func backfillWorkspaceDepartmentMembers(ctx context.Context, db *gorm.DB) error {
	if !db.Migrator().HasTable(&entity.UserTenant{}) || !db.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
		return nil
	}
	var memberships []entity.UserTenant
	if err := db.WithContext(ctx).
		Select("tenant_id", "user_id", "workspace_department_id").
		Where("status = ? AND workspace_department_id IS NOT NULL AND workspace_department_id <> ''", entity.TenantMembershipStatusJoined).
		Find(&memberships).Error; err != nil {
		return err
	}
	for _, m := range memberships {
		if m.WorkspaceDepartmentID == nil || *m.WorkspaceDepartmentID == "" {
			continue
		}
		row := entity.WorkspaceDepartmentMember{
			ID:           common.GenerateToken(),
			TenantID:     m.TenantID,
			DepartmentID: *m.WorkspaceDepartmentID,
			UserID:       m.UserID,
			IsPrimary:    true,
		}
		if err := db.WithContext(ctx).
			Clauses(clause.OnConflict{DoNothing: true}).
			Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

type builtinRoleSpec struct {
	baseRole    string
	name        string
	description string
	isDefault   bool
}

var builtinTenantRoles = []builtinRoleSpec{
	{baseRole: "owner", name: "Owner", description: "空间所有者，拥有全部管理与所有权转移权限"},
	{baseRole: "admin", name: "Admin", description: "空间管理员，管理成员、组织架构、模型及团队资源"},
	{baseRole: "normal", name: "Editor", description: "空间编辑者，可创建和维护被授权的知识库与资源", isDefault: true},
	{baseRole: "viewer", name: "Viewer", description: "只读成员，可检索问答与在线预览，禁止下载原件"},
}

func backfillBuiltinTenantRoles(ctx context.Context, db *gorm.DB) error {
	if !db.Migrator().HasTable(&entity.Tenant{}) || !db.Migrator().HasTable(&entity.TenantRole{}) {
		return nil
	}
	var tenants []entity.Tenant
	if err := db.WithContext(ctx).
		Select("id").
		Where("status = ?", string(entity.StatusValid)).
		Find(&tenants).Error; err != nil {
		return err
	}
	for _, t := range tenants {
		for _, spec := range builtinTenantRoles {
			role := entity.TenantRole{
				ID:          common.GenerateToken(),
				TenantID:    t.ID,
				Name:        spec.name,
				NameKey:     strings.ToLower(spec.name),
				BaseRole:    spec.baseRole,
				IsBuiltin:   true,
				IsDefault:   spec.isDefault,
				Description: spec.description,
			}
			if err := db.WithContext(ctx).
				Clauses(clause.OnConflict{DoNothing: true}).
				Create(&role).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func backfillDatasetResourceGrants(ctx context.Context, db *gorm.DB) error {
	if !db.Migrator().HasTable(&entity.Knowledgebase{}) || !db.Migrator().HasTable(&entity.ResourceGrant{}) {
		return nil
	}
	var datasets []entity.Knowledgebase
	if err := db.WithContext(ctx).
		Select("id", "tenant_id", "created_by", "permission").
		Where("status = ?", string(entity.StatusValid)).
		Find(&datasets).Error; err != nil {
		return err
	}
	for _, kb := range datasets {
		var existingCount int64
		if err := db.WithContext(ctx).Model(&entity.ResourceGrant{}).
			Where("tenant_id = ? AND resource_kind = ? AND resource_id = ?", kb.TenantID, "dataset", kb.ID).
			Count(&existingCount).Error; err != nil {
			return err
		}
		if existingCount > 0 {
			continue
		}
		if kb.CreatedBy != "" {
			ownerGrant := entity.ResourceGrant{
				ID:             common.GenerateToken(),
				TenantID:       kb.TenantID,
				ResourceKind:   "dataset",
				ResourceID:     kb.ID,
				SubjectType:    entity.GrantSubjectUser,
				SubjectID:      kb.CreatedBy,
				PermissionMask: backfillResourcePermissionOwner,
				GrantedBy:      kb.CreatedBy,
			}
			if err := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&ownerGrant).Error; err != nil {
				return err
			}
		}
		if kb.Permission == string(entity.TenantPermissionTeam) {
			teamGrant := entity.ResourceGrant{
				ID:             common.GenerateToken(),
				TenantID:       kb.TenantID,
				ResourceKind:   "dataset",
				ResourceID:     kb.ID,
				SubjectType:    entity.GrantSubjectTenant,
				SubjectID:      kb.TenantID,
				PermissionMask: backfillResourcePermissionWrite,
				GrantedBy:      kb.CreatedBy,
			}
			if err := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&teamGrant).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
