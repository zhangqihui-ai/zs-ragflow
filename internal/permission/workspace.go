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

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type workspaceState struct {
	shared bool
	active bool
}

func (e *evaluation) workspace(ctx context.Context, tenantID string) (workspaceState, error) {
	if state, ok := e.workspaces[tenantID]; ok {
		return state, nil
	}
	var state workspaceState
	if source, ok := e.source.(*databaseSource); ok && source.db != nil {
		var tenant entity.Tenant
		query := source.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).
			Select("workspace_type", "status").Where("id = ?", tenantID)
		err := query.Limit(1).Find(&tenant).Error
		switch {
		case err == nil:
			state.shared = tenant.SharesResources()
			state.active = tenant.Status != nil && *tenant.Status == string(entity.StatusValid)
		case !source.db.Migrator().HasTable(&entity.Tenant{}):
		default:
			return workspaceState{}, err
		}
	}
	e.workspaces[tenantID] = state
	return state, nil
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
	switch resource.Ref.Kind {
	case ResourceKindAgentSession, ResourceKindChatSession:
		if resource.CreatedBy != userID || (resource.Visibility == VisibilityPrivate && resource.OwnerUserID != userID && resource.Ref.Kind == ResourceKindChatSession) {
			return Access{}, ErrPermissionDenied
		}
		return resourceAccessWithOperations(resource, AccessSourceCreator, resource.OwnerOperations), nil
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
		if isAdmin && resource.Visibility != VisibilityPrivate && grantMask < ResourcePermissionManage {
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
