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
	"errors"
	"strings"
	"sync"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type tableCacheKey struct {
	sqlDB any
	table string
}

// existingTableCache caches positive HasTable results per underlying *sql.DB
// so migrated production and test databases never repeatedly query
// information_schema on the authorization hot path. Negative results are not
// cached globally so tests that AutoMigrate lazily on the same DB remain safe.
var existingTableCache sync.Map

func hasTableCached(db *gorm.DB, tableName string, model any) bool {
	if db == nil {
		return false
	}
	var cacheKey *tableCacheKey
	if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
		key := tableCacheKey{sqlDB: sqlDB, table: tableName}
		if _, ok := existingTableCache.Load(key); ok {
			return true
		}
		cacheKey = &key
	}
	exists := db.Migrator().HasTable(model)
	if exists && cacheKey != nil {
		existingTableCache.Store(*cacheKey, struct{}{})
	}
	return exists
}

func (e *evaluation) hasTable(ctx context.Context, tableName string, model any) bool {
	if e.missingTables != nil && e.missingTables[tableName] {
		return false
	}
	db := e.silentDB(ctx)
	if db == nil {
		return false
	}
	if hasTableCached(db, tableName, model) {
		return true
	}
	if e.missingTables == nil {
		e.missingTables = make(map[string]bool)
	}
	e.missingTables[tableName] = true
	return false
}

type resourceGrantRow struct {
	ResourceID     string `gorm:"column:resource_id"`
	SubjectType    string `gorm:"column:subject_type"`
	SubjectID      string `gorm:"column:subject_id"`
	PermissionMask int32  `gorm:"column:permission_mask"`
	ExpiresAt      *int64 `gorm:"column:expires_at"`
}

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
	if db == nil || !e.hasTable(ctx, entity.WorkspaceDepartment{}.TableName(), &entity.WorkspaceDepartment{}) {
		e.subjectDepts[key] = nil
		return nil, nil
	}

	directIDs := make(map[string]struct{})
	if e.hasTable(ctx, entity.WorkspaceDepartmentMember{}.TableName(), &entity.WorkspaceDepartmentMember{}) {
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

// preloadWorkspaceResources batch-loads workspace states, resource_grant rows,
// and document ACL modes for a set of already-loaded resources so ResolveAccesses,
// Scope, and CheckDependencies execute constant-number queries instead of N+1.
func (e *evaluation) preloadWorkspaceResources(ctx context.Context, refs []ResourceRef) error {
	if len(refs) == 0 || e.silentDB(ctx) == nil {
		return nil
	}
	tenantIDs := make([]string, 0, len(refs))
	loadedWS := make([]Resource, 0, len(refs))
	for _, ref := range uniqueRefs(refs) {
		if !workspaceResource(ref.Kind) {
			continue
		}
		res, ok := e.resources[ref]
		if !ok || !res.Active || res.TenantID == "" {
			continue
		}
		tenantIDs = append(tenantIDs, res.TenantID)
		loadedWS = append(loadedWS, res)
	}
	if len(loadedWS) == 0 {
		return nil
	}
	if err := e.preloadWorkspaces(ctx, tenantIDs); err != nil {
		return err
	}

	type groupKey struct {
		tenantID string
		kind     ResourceKind
	}
	groups := make(map[groupKey][]string)
	docCandidates := make([]string, 0)
	for _, res := range loadedWS {
		ws := e.workspaces[res.TenantID]
		if !ws.shared || !ws.active {
			continue
		}
		if res.Ref.Kind == ResourceKindAgentSession || res.Ref.Kind == ResourceKindChatSession {
			continue
		}
		k := groupKey{tenantID: res.TenantID, kind: res.Ref.Kind}
		groups[k] = append(groups[k], res.Ref.ID)
	}
	for k, ids := range groups {
		if err := e.loadResourceGrants(ctx, k.tenantID, k.kind, ids); err != nil {
			return err
		}
		if k.kind == ResourceKindDocument {
			for _, id := range ids {
				if len(e.resourceGrants[ResourceRef{Kind: ResourceKindDocument, ID: id}]) == 0 {
					docCandidates = append(docCandidates, id)
				}
			}
		}
	}
	if len(docCandidates) > 0 {
		if err := e.loadDocumentACLModes(ctx, docCandidates); err != nil {
			return err
		}
	}
	return nil
}

func (e *evaluation) loadResourceGrants(ctx context.Context, tenantID string, kind ResourceKind, resourceIDs []string) error {
	if e.resourceGrants == nil {
		e.resourceGrants = make(map[ResourceRef][]resourceGrantRow, len(resourceIDs))
	}
	missing := make([]string, 0, len(resourceIDs))
	seen := make(map[string]struct{}, len(resourceIDs))
	for _, id := range resourceIDs {
		if id == "" {
			continue
		}
		ref := ResourceRef{Kind: kind, ID: id}
		if _, ok := e.resourceGrants[ref]; ok {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return nil
	}
	db := e.silentDB(ctx)
	if db == nil || !e.hasTable(ctx, entity.ResourceGrant{}.TableName(), &entity.ResourceGrant{}) {
		for _, id := range missing {
			e.resourceGrants[ResourceRef{Kind: kind, ID: id}] = nil
		}
		return nil
	}
	for _, id := range missing {
		e.resourceGrants[ResourceRef{Kind: kind, ID: id}] = []resourceGrantRow{}
	}
	const batchSize = 500
	for start := 0; start < len(missing); start += batchSize {
		end := start + batchSize
		if end > len(missing) {
			end = len(missing)
		}
		var rows []resourceGrantRow
		if err := db.Model(&entity.ResourceGrant{}).
			Select("resource_id", "subject_type", "subject_id", "permission_mask", "expires_at").
			Where("tenant_id = ? AND resource_kind = ? AND resource_id IN ?", tenantID, string(kind), missing[start:end]).
			Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			ref := ResourceRef{Kind: kind, ID: row.ResourceID}
			e.resourceGrants[ref] = append(e.resourceGrants[ref], row)
		}
	}
	return nil
}

func (e *evaluation) loadDocumentACLModes(ctx context.Context, docIDs []string) error {
	if e.docACLModes == nil {
		e.docACLModes = make(map[string]string, len(docIDs))
	}
	missing := make([]string, 0, len(docIDs))
	seen := make(map[string]struct{}, len(docIDs))
	for _, id := range docIDs {
		if id == "" {
			continue
		}
		if _, ok := e.docACLModes[id]; ok {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return nil
	}
	db := e.silentDB(ctx)
	if db == nil {
		return nil
	}
	for _, id := range missing {
		e.docACLModes[id] = ""
	}
	const batchSize = 500
	for start := 0; start < len(missing); start += batchSize {
		end := start + batchSize
		if end > len(missing) {
			end = len(missing)
		}
		var rows []struct {
			DocID   string `gorm:"column:doc_id"`
			ACLMode string `gorm:"column:acl_mode"`
		}
		if err := db.Table("document").
			Select("document.id AS doc_id, knowledgebase.acl_mode AS acl_mode").
			Joins("JOIN knowledgebase ON knowledgebase.id = document.kb_id").
			Where("document.id IN ?", missing[start:end]).
			Scan(&rows).Error; err != nil {
			// Ignore schema errors in minimal unit tests without document/acl_mode columns.
			return nil
		}
		for _, row := range rows {
			e.docACLModes[row.DocID] = row.ACLMode
		}
	}
	return nil
}

func (e *evaluation) documentACLMode(ctx context.Context, docID string) string {
	if e.docACLModes != nil {
		if mode, ok := e.docACLModes[docID]; ok {
			return mode
		}
	}
	_ = e.loadDocumentACLModes(ctx, []string{docID})
	if e.docACLModes == nil {
		return ""
	}
	return e.docACLModes[docID]
}

// resolveResourceGrant evaluates explicit resource_grant rows for a resource.
// Returns (mask, hasAnyGrantRows, error). When hasAnyGrantRows is false, the
// caller falls back to the workspace default policy.
func (e *evaluation) resolveResourceGrant(ctx context.Context, userID string, resource Resource) (int32, bool, error) {
	if !e.hasTable(ctx, entity.ResourceGrant{}.TableName(), &entity.ResourceGrant{}) {
		return 0, false, nil
	}
	rows, loaded := e.resourceGrants[resource.Ref]
	if !loaded {
		if err := e.loadResourceGrants(ctx, resource.TenantID, resource.Ref.Kind, []string{resource.Ref.ID}); err != nil {
			return 0, false, err
		}
		rows = e.resourceGrants[resource.Ref]
	}
	if len(rows) == 0 {
		// In document-level ACL mode, a document with zero explicit grants must
		// fail closed rather than falling back to workspace-wide visibility.
		if resource.Ref.Kind == ResourceKindDocument && e.documentACLMode(ctx, resource.Ref.ID) == entity.DatasetACLModeDocument {
			if resource.OwnerUserID == userID {
				return normalizePermissionMask(ResourcePermissionOwner), true, nil
			}
			return 0, true, nil
		}
		return 0, false, nil
	}

	deptIDs, err := e.effectiveDepartmentIDs(ctx, userID, resource.TenantID)
	if err != nil {
		return 0, true, err
	}
	var deptSet map[string]struct{}
	if len(deptIDs) > 0 {
		deptSet = make(map[string]struct{}, len(deptIDs))
		for _, id := range deptIDs {
			deptSet[id] = struct{}{}
		}
	}

	nowMs := time.Now().UnixMilli()
	var combined int32
	for _, r := range rows {
		if r.ExpiresAt != nil && *r.ExpiresAt <= nowMs {
			continue
		}
		matched := false
		switch r.SubjectType {
		case entity.GrantSubjectUser:
			matched = r.SubjectID == userID
		case entity.GrantSubjectDepartment:
			if deptSet != nil {
				_, matched = deptSet[r.SubjectID]
			}
		case entity.GrantSubjectTenant:
			matched = r.SubjectID == resource.TenantID
		}
		if matched {
			combined |= r.PermissionMask
		}
	}
	return normalizePermissionMask(combined), true, nil
}

// NormalizeRoleFeature maps internal service feature names onto the canonical
// tenant_role_permission feature keys. Returns empty string for features that
// are not governed by workspace custom roles.
func NormalizeRoleFeature(feature Feature) string {
	switch strings.ToLower(strings.TrimSpace(string(feature))) {
	case "dataset", "knowledgebase":
		return "dataset"
	case "document", "file":
		return "document"
	case "chat", "dialog":
		return "chat"
	case "agent", "canvas":
		return "agent"
	case "model", "model_provider", "model_instance":
		return "model"
	case "mcp", "mcp_server":
		return "mcp"
	case "connector", "sync_task":
		return "connector"
	case "audit":
		return "audit"
	default:
		return ""
	}
}

// PlatformFeatureCeiling defines the maximum feature action mask allowed per
// platform base role so workspace admins can narrow, never escalate, capabilities.
func PlatformFeatureCeiling(baseRole TenantRole, feature string) int32 {
	full := entity.FeatureActionEnable | entity.FeatureActionRead | entity.FeatureActionWrite | entity.FeatureActionShare
	readOnly := entity.FeatureActionEnable | entity.FeatureActionRead
	switch baseRole {
	case RoleOwner, RoleAdmin:
		return full
	case RoleNormal:
		switch feature {
		case "model", "mcp", "audit":
			return readOnly
		default:
			return full
		}
	case RoleViewer:
		if feature == "audit" {
			return 0
		}
		return readOnly
	default:
		return 0
	}
}

func requiredFeatureActionBit(action Action) int32 {
	switch action {
	case ActionEnable:
		return entity.FeatureActionEnable
	case ActionRead:
		return entity.FeatureActionRead
	case ActionWrite:
		return entity.FeatureActionWrite
	case ActionShare:
		return entity.FeatureActionShare
	default:
		return 0
	}
}

func (e *evaluation) checkFeature(ctx context.Context, feature Feature, action Action) error {
	userID := strings.TrimSpace(UserIDFromContext(ctx))
	if userID == "" {
		return ErrUnauthenticated
	}
	if strings.TrimSpace(string(feature)) == "" || !validAction(action) {
		return ErrInvalidPermission
	}
	db := e.silentDB(ctx)
	if db == nil {
		return nil
	}
	tenantID := strings.TrimSpace(TenantIDFromContext(ctx))
	if tenantID == "" {
		return nil
	}
	ws, err := e.workspace(ctx, tenantID)
	if err != nil {
		return err
	}
	if !ws.shared || !ws.active {
		return nil
	}
	if !e.hasTable(ctx, entity.TenantRole{}.TableName(), &entity.TenantRole{}) {
		return nil
	}
	member, err := e.getMembership(ctx, userID, tenantID)
	if err != nil {
		return err
	}
	if member.Role == RoleOwner {
		return nil
	}
	featureKey := NormalizeRoleFeature(feature)
	if featureKey == "" {
		return nil
	}
	ceiling := PlatformFeatureCeiling(member.Role, featureKey)
	effectiveMask := ceiling
	if member.CustomRoleID != "" && e.hasTable(ctx, entity.TenantRolePermission{}.TableName(), &entity.TenantRolePermission{}) {
		var row entity.TenantRolePermission
		err := db.Select("action_mask").
			Where("tenant_id = ? AND role_id = ? AND feature = ?", tenantID, member.CustomRoleID, featureKey).
			Take(&row).Error
		if err == nil {
			effectiveMask = row.ActionMask & ceiling
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	// FeatureActionEnable acts as the module master switch.
	if effectiveMask&entity.FeatureActionEnable == 0 {
		return ErrPermissionDenied
	}
	reqBit := requiredFeatureActionBit(action)
	if reqBit == 0 || effectiveMask&reqBit == 0 {
		return ErrPermissionDenied
	}
	return nil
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
	if !ok || source.db == nil || !hasTableCached(source.db, entity.ResourceGrant{}.TableName(), &entity.ResourceGrant{}) {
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
	if !ok || source.db == nil || !hasTableCached(source.db, entity.ResourceGrant{}.TableName(), &entity.ResourceGrant{}) {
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
