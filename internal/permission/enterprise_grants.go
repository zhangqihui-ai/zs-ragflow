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

package permission

import (
	"context"
	"strings"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (e *evaluation) silentDB(ctx context.Context) *gorm.DB {
	source, ok := e.source.(*databaseSource)
	if !ok || source.db == nil {
		return nil
	}
	return source.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

// effectiveDepartmentIDs resolves all department IDs for userID
// in tenantID, including every ancestor along each materialized path, cached
// per request evaluation.
func (e *evaluation) effectiveDepartmentIDs(ctx context.Context, userID, tenantID string) ([]string, error) {
	if e.subjectDepts == nil {
		e.subjectDepts = make(map[string][]string)
	}
	key := userID + "\x00" + tenantID
	if cached, ok := e.subjectDepts[key]; ok {
		return cached, nil
	}
	db := e.silentDB(ctx)
	if db == nil || !db.Migrator().HasTable(&entity.WorkspaceDepartment{}) {
		e.subjectDepts[key] = nil
		return nil, nil
	}

	directIDs := make(map[string]struct{})
	if db.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
		var rows []string
		if err := db.Model(&entity.WorkspaceDepartmentMember{}).
			Where("tenant_id = ? AND user_id = ?", tenantID, userID).
			Pluck("department_id", &rows).Error; err != nil {
			return nil, err
		}
		for _, id := range rows {
			if id != "" {
				directIDs[id] = struct{}{}
			}
		}
	}
	// Include legacy single-column department link if present.
	var legacyDeptID *string
	var ut entity.UserTenant
	if err := db.Select("workspace_department_id").
		Where("tenant_id = ? AND user_id = ? AND status = ?", tenantID, userID, entity.TenantMembershipStatusJoined).
		Limit(1).Find(&ut).Error; err == nil {
		legacyDeptID = ut.WorkspaceDepartmentID
	}
	if legacyDeptID != nil && *legacyDeptID != "" {
		directIDs[*legacyDeptID] = struct{}{}
	}
	if len(directIDs) == 0 {
		e.subjectDepts[key] = nil
		return nil, nil
	}

	ids := make([]string, 0, len(directIDs))
	for id := range directIDs {
		ids = append(ids, id)
	}
	var depts []entity.WorkspaceDepartment
	if err := db.Select("id", "path", "parent_id").
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Find(&depts).Error; err != nil {
		return nil, err
	}

	expanded := make(map[string]struct{}, len(ids)*2)
	for _, id := range ids {
		expanded[id] = struct{}{}
	}
	for _, dept := range depts {
		trimmed := strings.Trim(dept.Path, "/")
		if trimmed != "" {
			for _, seg := range strings.Split(trimmed, "/") {
				if seg != "" {
					expanded[seg] = struct{}{}
				}
			}
		} else if dept.ParentID != nil && *dept.ParentID != "" {
			expanded[*dept.ParentID] = struct{}{}
		}
	}

	result := make([]string, 0, len(expanded))
	for id := range expanded {
		result = append(result, id)
	}
	e.subjectDepts[key] = result
	return result, nil
}

// resolveResourceGrant evaluates explicit resource_grant rows for a resource.
// Returns (mask, hasAnyGrantRows, error). When hasAnyGrantRows is false, the
// caller falls back to the workspace default policy.
func (e *evaluation) resolveResourceGrant(ctx context.Context, userID string, resource Resource) (int32, bool, error) {
	db := e.silentDB(ctx)
	if db == nil || !db.Migrator().HasTable(&entity.ResourceGrant{}) {
		return 0, false, nil
	}
	nowMs := time.Now().UnixMilli()
	var totalRows int64
	if err := db.Model(&entity.ResourceGrant{}).
		Where("tenant_id = ? AND resource_kind = ? AND resource_id = ?", resource.TenantID, string(resource.Ref.Kind), resource.Ref.ID).
		Count(&totalRows).Error; err != nil {
		return 0, false, err
	}
	if totalRows == 0 {
		// In document-level ACL mode, a document with zero explicit grants must
		// fail closed rather than falling back to workspace-wide visibility.
		if resource.Ref.Kind == ResourceKindDocument {
			var aclMode string
			if err := db.Table("document").
				Select("knowledgebase.acl_mode").
				Joins("JOIN knowledgebase ON knowledgebase.id = document.kb_id").
				Where("document.id = ?", resource.Ref.ID).
				Limit(1).Scan(&aclMode).Error; err == nil && aclMode == entity.DatasetACLModeDocument {
				if resource.OwnerUserID == userID {
					return normalizePermissionMask(ResourcePermissionOwner), true, nil
				}
				return 0, true, nil
			}
		}
		return 0, false, nil
	}

	deptIDs, err := e.effectiveDepartmentIDs(ctx, userID, resource.TenantID)
	if err != nil {
		return 0, true, err
	}

	q := db.Model(&entity.ResourceGrant{}).
		Select("permission_mask").
		Where("tenant_id = ? AND resource_kind = ? AND resource_id = ?", resource.TenantID, string(resource.Ref.Kind), resource.Ref.ID).
		Where("expires_at IS NULL OR expires_at > ?", nowMs)
	if len(deptIDs) > 0 {
		q = q.Where(
			"(subject_type = ? AND subject_id = ?) OR (subject_type = ? AND subject_id IN ?) OR (subject_type = ? AND subject_id = ?)",
			entity.GrantSubjectUser, userID,
			entity.GrantSubjectDepartment, deptIDs,
			entity.GrantSubjectTenant, resource.TenantID,
		)
	} else {
		q = q.Where(
			"(subject_type = ? AND subject_id = ?) OR (subject_type = ? AND subject_id = ?)",
			entity.GrantSubjectUser, userID,
			entity.GrantSubjectTenant, resource.TenantID,
		)
	}

	var masks []int32
	if err := q.Pluck("permission_mask", &masks).Error; err != nil {
		return 0, true, err
	}
	var combined int32
	for _, m := range masks {
		combined |= m
	}
	return normalizePermissionMask(combined), true, nil
}

// normalizePermissionMask enforces hierarchical inclusion:
// Owner -> Manage -> Write -> Read.
func normalizePermissionMask(mask int32) int32 {
	if mask&ResourcePermissionOwner != 0 {
		return ResourcePermissionOwner | ResourcePermissionManage | ResourcePermissionWrite | ResourcePermissionRead
	}
	if mask&ResourcePermissionManage != 0 {
		return ResourcePermissionManage | ResourcePermissionWrite | ResourcePermissionRead
	}
	if mask&ResourcePermissionWrite != 0 {
		return ResourcePermissionWrite | ResourcePermissionRead
	}
	if mask&ResourcePermissionRead != 0 {
		return ResourcePermissionRead
	}
	return 0
}

func operationsForPermissionMask(kind ResourceKind, mask int32, role TenantRole) ([]Operation, int32) {
	mask = normalizePermissionMask(mask)
	if mask == 0 {
		return nil, 0
	}
	// Viewer role ceiling: viewers can never exceed Read/Use/Run (no raw download/edit/delete).
	if role == RoleViewer {
		ops := []Operation{OperationRead, OperationUse, OperationRun}
		if kind == ResourceKindChat {
			ops = append(ops, OperationCreate)
		}
		return ops, ResourcePermissionRead
	}
	ops := []Operation{OperationRead, OperationUse, OperationRun}
	if mask&ResourcePermissionWrite != 0 {
		ops = append(ops, OperationCreate, OperationUpdate, OperationDeleteContent)
	}
	if mask&ResourcePermissionManage != 0 {
		ops = append(ops, OperationDelete, OperationShare)
	}
	return ops, mask
}

func requiredPermissionMaskForOperation(op Operation) int32 {
	switch op {
	case OperationRead, OperationUse, OperationRun:
		return ResourcePermissionRead
	case OperationCreate, OperationUpdate, OperationDeleteContent:
		return ResourcePermissionWrite
	case OperationDelete, OperationShare:
		return ResourcePermissionManage
	default:
		return ResourcePermissionOwner
	}
}

// GrantResourceOwner persists the creator's owner grant when resource_grant exists.
func (p *communityPolicy) GrantResourceOwner(ctx context.Context, ref ResourceRef) error {
	userID := strings.TrimSpace(UserIDFromContext(ctx))
	if userID == "" {
		return ErrUnauthenticated
	}
	tenantID := strings.TrimSpace(TenantIDFromContext(ctx))
	if tenantID == "" {
		tenantID = userID
	}
	if !validResourceRef(ref) {
		return ErrInvalidPermission
	}
	source, ok := p.source.(*databaseSource)
	if !ok || source.db == nil || !source.db.Migrator().HasTable(&entity.ResourceGrant{}) {
		return nil
	}
	grant := entity.ResourceGrant{
		ID:             common.GenerateToken(),
		TenantID:       tenantID,
		ResourceKind:   string(ref.Kind),
		ResourceID:     ref.ID,
		SubjectType:    entity.GrantSubjectUser,
		SubjectID:      userID,
		PermissionMask: ResourcePermissionOwner,
		GrantedBy:      userID,
	}
	return source.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&grant).Error
}

// enterpriseDatasetQueryScope compiles dataset authorization into a SQL WHERE
// predicate so listing, counting, and deep pagination happen in the database.
func (p *communityPolicy) enterpriseDatasetQueryScope(ctx context.Context, query ScopeQuery) (QueryScope, bool, error) {
	if query.Kind != ResourceKindDataset || query.Entry != nil || query.Parent.ID != "" {
		return QueryScope{}, false, nil
	}
	userID := strings.TrimSpace(UserIDFromContext(ctx))
	if userID == "" {
		return QueryScope{}, false, ErrUnauthenticated
	}
	if !validOperation(query.Operation) {
		return QueryScope{}, false, ErrInvalidPermission
	}
	tenantID := strings.TrimSpace(query.TenantID)
	if tenantID == "" {
		tenantID = strings.TrimSpace(TenantIDFromContext(ctx))
	}
	if tenantID == "" {
		return QueryScope{}, false, nil
	}
	if current := TenantIDFromContext(ctx); current != "" && current != tenantID {
		return QueryScope{}, true, nil
	}
	source, ok := p.source.(*databaseSource)
	if !ok || source.db == nil || !source.db.Migrator().HasTable(&entity.ResourceGrant{}) {
		return QueryScope{}, false, nil
	}

	eval := newEvaluation(p.source)
	ws, err := eval.workspace(ctx, tenantID)
	if err != nil {
		return QueryScope{}, false, err
	}
	if !ws.shared || !ws.active {
		return QueryScope{}, false, nil
	}
	member, err := eval.getMembership(ctx, userID, tenantID)
	if err != nil || member == nil || !membershipSatisfies(member, TenantMember) {
		return QueryScope{}, true, nil // zero QueryScope fails closed (1 = 0)
	}
	requiredMask := requiredPermissionMaskForOperation(query.Operation)
	if member.Role == RoleViewer && requiredMask > ResourcePermissionRead {
		return QueryScope{}, true, nil
	}
	deptIDs, err := eval.effectiveDepartmentIDs(ctx, userID, tenantID)
	if err != nil {
		return QueryScope{}, false, err
	}
	isAdmin := member.Role == RoleOwner || member.Role == RoleAdmin
	nowMs := time.Now().UnixMilli()

	// Build bitmask threshold: any grant with mask >= requiredMask satisfies
	// because Owner(8) > Manage(4) > Write(2) > Read(1).
	scope := QueryScope{
		apply: func(db *gorm.DB) *gorm.DB {
			db = db.Where("knowledgebase.tenant_id = ? AND knowledgebase.status = ?", tenantID, string(entity.StatusValid))
			if HasManagementAccess(ctx, userID, tenantID) {
				return db
			}
			db = db.Where("(knowledgebase.permission <> ? OR knowledgebase.created_by = ?)", string(entity.TenantPermissionMe), userID)
			var grantMatchSQL string
			var grantArgs []interface{}
			if len(deptIDs) > 0 {
				grantMatchSQL = `EXISTS (
					SELECT 1 FROM resource_grant g
					WHERE g.tenant_id = knowledgebase.tenant_id
					  AND g.resource_kind = 'dataset'
					  AND g.resource_id = knowledgebase.id
					  AND (g.expires_at IS NULL OR g.expires_at > ?)
					  AND g.permission_mask >= ?
					  AND (
						(g.subject_type = 'user' AND g.subject_id = ?)
						OR (g.subject_type = 'department' AND g.subject_id IN ?)
						OR (g.subject_type = 'tenant' AND g.subject_id = ?)
					  )
				)`
				grantArgs = []interface{}{nowMs, requiredMask, userID, deptIDs, tenantID}
			} else {
				grantMatchSQL = `EXISTS (
					SELECT 1 FROM resource_grant g
					WHERE g.tenant_id = knowledgebase.tenant_id
					  AND g.resource_kind = 'dataset'
					  AND g.resource_id = knowledgebase.id
					  AND (g.expires_at IS NULL OR g.expires_at > ?)
					  AND g.permission_mask >= ?
					  AND (
						(g.subject_type = 'user' AND g.subject_id = ?)
						OR (g.subject_type = 'tenant' AND g.subject_id = ?)
					  )
				)`
				grantArgs = []interface{}{nowMs, requiredMask, userID, tenantID}
			}

			// Admins can manage non-private team datasets even without an explicit grant row,
			// but NEVER bypass private datasets owned by other users.
			if isAdmin {
				return db.Where("("+grantMatchSQL+" OR knowledgebase.permission = ? OR knowledgebase.created_by = ?)", append(grantArgs, string(entity.TenantPermissionTeam), userID)...)
			}

			// Fallback for datasets that have not yet been backfilled into resource_grant.
			noGrantSQL := `NOT EXISTS (
				SELECT 1 FROM resource_grant g0
				WHERE g0.tenant_id = knowledgebase.tenant_id
				  AND g0.resource_kind = 'dataset'
				  AND g0.resource_id = knowledgebase.id
			)`
			if requiredMask >= ResourcePermissionManage {
				return db.Where("("+grantMatchSQL+" OR ("+noGrantSQL+" AND knowledgebase.created_by = ?))", append(grantArgs, userID)...)
			}
			return db.Where(
				"("+grantMatchSQL+" OR ("+noGrantSQL+" AND (knowledgebase.permission = ? OR knowledgebase.created_by = ?)))",
				append(grantArgs, string(entity.TenantPermissionTeam), userID)...,
			)
		},
	}
	return scope, true, nil
}
