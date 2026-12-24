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

	"ragflow/internal/entity"
)

type workspaceState struct {
	shared bool
	active bool
}

func (e *evaluation) workspace(ctx context.Context, tenantID string) (workspaceState, error) {
	if state, ok := e.workspaces[tenantID]; ok {
		return state, nil
	}
	if err := e.preloadWorkspaces(ctx, []string{tenantID}); err != nil {
		return workspaceState{}, err
	}
	return e.workspaces[tenantID], nil
}

func (e *evaluation) preloadWorkspaces(ctx context.Context, tenantIDs []string) error {
	missing := make([]string, 0, len(tenantIDs))
	seen := make(map[string]struct{}, len(tenantIDs))
	for _, id := range tenantIDs {
		if id == "" {
			continue
		}
		if _, ok := e.workspaces[id]; ok {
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
		for _, id := range missing {
			e.workspaces[id] = workspaceState{}
		}
		return nil
	}
	if !e.hasTable(ctx, entity.Tenant{}.TableName(), &entity.Tenant{}) {
		for _, id := range missing {
			e.workspaces[id] = workspaceState{}
		}
		return nil
	}
	for _, id := range missing {
		e.workspaces[id] = workspaceState{}
	}
	const batchSize = 500
	for start := 0; start < len(missing); start += batchSize {
		end := start + batchSize
		if end > len(missing) {
			end = len(missing)
		}
		var tenants []entity.Tenant
		if err := db.Select("id", "workspace_type", "status").
			Where("id IN ?", missing[start:end]).
			Find(&tenants).Error; err != nil {
			return err
		}
		for _, tenant := range tenants {
			e.workspaces[tenant.ID] = workspaceState{
				shared: tenant.SharesResources(),
				active: tenant.Status != nil && *tenant.Status == string(entity.StatusValid),
			}
		}
	}
	return nil
}

func workspaceResource(kind ResourceKind) bool {
	switch kind {
	case ResourceKindDataset, ResourceKindDocument, ResourceKindCanvas, ResourceKindAgentSession,
		ResourceKindMemory, ResourceKindChat, ResourceKindChatSession, ResourceKindSearchApp,
		ResourceKindModelProvider, ResourceKindModelInstance, ResourceKindModel, ResourceKindMCPServer:
		return true
	default:
		return false
	}
}

func (e *evaluation) resolveWorkspaceResource(ctx context.Context, userID string, resource Resource, workspace workspaceState) (Access, error) {
	if !workspace.active {
		return Access{}, ErrResourceNotFound
	}
	tenantID := TenantIDFromContext(ctx)
	if tenantID == "" {
		tenantID = userID
	}
	if tenantID != resource.TenantID {
		return Access{}, ErrPermissionDenied
	}
	member, err := e.getMembership(ctx, userID, resource.TenantID)
	if err != nil {
		return Access{}, err
	}

	if !membershipSatisfies(member, TenantMember) {
		return Access{}, ErrMembershipNotFound
	}
	if HasManagementAccess(ctx, userID, tenantID) {
		access := resourceAccess(resource, AccessSourceOwner)
		access.PermissionMask = normalizePermissionMask(ResourcePermissionOwner)
		return access, nil
	}
	switch resource.Ref.Kind {
	case ResourceKindAgentSession, ResourceKindChatSession:
		if resource.CreatedBy != userID || (resource.Visibility == VisibilityPrivate && resource.OwnerUserID != userID && resource.Ref.Kind == ResourceKindChatSession) {
			return Access{}, ErrPermissionDenied
		}
		return resourceAccessWithOperations(resource, AccessSourceCreator, resource.OwnerOperations), nil
	}

	if resource.Ref.Kind == ResourceKindDataset && resource.Visibility == VisibilityPrivate && resource.CreatedBy != userID {
		return Access{}, ErrPermissionDenied
	}
	if resource.Ref.Kind == ResourceKindDocument {
		if db := e.silentDB(ctx); db != nil {
			var doc entity.Document
			if err := db.Select("kb_id").Where("id=?", resource.Ref.ID).Take(&doc).Error; err != nil {
				return Access{}, err
			}
			parent, err := e.resolveAccess(ctx, ResourceRef{Kind: ResourceKindDataset, ID: doc.KbID})
			if err != nil {
				return Access{}, err
			}
			var kb entity.Knowledgebase
			if err := db.Select("acl_mode").Where("id=?", doc.KbID).Take(&kb).Error; err != nil {
				return Access{}, err
			}
			if kb.ACLMode != entity.DatasetACLModeDocument || parent.Allows(OperationShare) {
				parent.Resource = resource.Ref
				return parent, nil
			}
		}
	}
	// Check explicit resource_grant ACL first (user + nested departments + tenant).
	if grantMask, hasGrants, err := e.resolveResourceGrant(ctx, userID, resource); err != nil {
		return Access{}, err
	} else if hasGrants {
		adminErr := e.checkTenantForUser(ctx, userID, resource.TenantID, TenantAdmin)
		if adminErr != nil && !errors.Is(adminErr, ErrMembershipNotFound) && !errors.Is(adminErr, ErrPermissionDenied) {
			return Access{}, adminErr
		}
		isAdmin := adminErr == nil
		// Admins manage non-private workspace resources, but never bypass another user's private resource.
		if isAdmin && (resource.Visibility == VisibilityTenant || (resource.Visibility == VisibilityShared && grantMask != 0)) && grantMask < ResourcePermissionManage {
			grantMask = normalizePermissionMask(grantMask | ResourcePermissionManage)
		}
		if grantMask == 0 {
			return Access{}, ErrPermissionDenied
		}
		ops, effectiveMask := operationsForPermissionMask(resource.Ref.Kind, grantMask, member.Role)
		if len(ops) == 0 {
			return Access{}, ErrPermissionDenied
		}
		source := AccessSourceShared
		if effectiveMask&ResourcePermissionOwner != 0 {
			source = AccessSourceOwner
		}
		access := resourceAccessWithOperations(resource, source, ops)
		access.PermissionMask = effectiveMask
		return access, nil
	}

	switch resource.Ref.Kind {
	case ResourceKindDataset, ResourceKindDocument, ResourceKindChat:
		if resource.Visibility == VisibilityPrivate {
			if resource.OwnerUserID != userID {
				return Access{}, ErrPermissionDenied
			}
			if member.Role != RoleViewer {
				return resourceAccess(resource, AccessSourceOwner), nil
			}
		}
	}

	if resource.Ref.Kind == ResourceKindDataset && resource.Visibility == VisibilityShared && resource.CreatedBy != userID {
		return Access{}, ErrPermissionDenied
	}
	operations := []Operation{OperationRead, OperationUse, OperationRun}
	if member.Role == RoleViewer {
		if resource.Ref.Kind == ResourceKindChat {
			operations = append(operations, OperationCreate)
		}
		access := resourceAccessWithOperations(resource, AccessSourceTenant, operations)
		access.PermissionMask = ResourcePermissionRead
		return access, nil
	}
	operations = append(operations, OperationUpdate, OperationCreate, OperationDeleteContent)
	// Only the resource owner/creator or workspace admin/owner may delete a dataset.
	if resource.Ref.Kind == ResourceKindDataset && resource.OwnerUserID == userID {
		operations = append(operations, OperationDelete, OperationShare)
	}
	admin := e.checkTenantForUser(ctx, userID, resource.TenantID, TenantAdmin)
	if admin != nil && !errors.Is(admin, ErrMembershipNotFound) && !errors.Is(admin, ErrPermissionDenied) {
		return Access{}, admin
	}
	if admin != nil {
		switch resource.Ref.Kind {
		case ResourceKindModelProvider, ResourceKindModelInstance, ResourceKindMCPServer:
			operations = []Operation{OperationRead, OperationUse}
		}
	} else {
		operations = append(operations, OperationDelete, OperationShare)
	}
	return resourceAccessWithOperations(resource, AccessSourceTenant, operations), nil
}

type managementKey struct{}
type managementIdentity struct{ user, tenant string }

// WithManagementAccess is only set after server-side platform session validation.
func WithManagementAccess(ctx context.Context, user, tenant string) context.Context {
	return context.WithValue(ctx, managementKey{}, managementIdentity{user, tenant})
}
func HasManagementAccess(ctx context.Context, user, tenant string) bool {
	auth, ok := ctx.Value(managementKey{}).(managementIdentity)
	return ok && user != "" && tenant != "" && auth.user == user && auth.tenant == tenant
}
