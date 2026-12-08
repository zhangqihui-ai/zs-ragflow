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

	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
)

// WorkspaceTeam is a team available to the signed-in user.
type WorkspaceTeam struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	WorkspaceType string `json:"workspace_type"`
	Role          string `json:"role"`
}

// WorkspaceTeams lists the user's active teams and identifies the current team.
func (s *UserService) WorkspaceTeams(ctx context.Context) (string, []WorkspaceTeam, error) {
	currentID, err := requireCurrentTenantID(ctx)
	if err != nil {
		return "", nil, err
	}
	if selected := permission.WorkspaceTeamFromContext(ctx); selected != "" {
		currentID = selected
	}
	teams, err := listWorkspaceTeams(ctx, dao.DB)
	return currentID, teams, err
}

func listWorkspaceTeams(ctx context.Context, db *gorm.DB) ([]WorkspaceTeam, error) {
	var candidates []WorkspaceTeam
	if err := db.WithContext(ctx).Model(&entity.Tenant{}).
		Select("tenant.id, tenant.name, tenant.workspace_type, user_tenant.role").
		Joins("JOIN user_tenant ON user_tenant.tenant_id = tenant.id").
		Where("tenant.status = ? AND user_tenant.user_id = ? AND user_tenant.status = ?",
			string(entity.StatusValid), permission.UserIDFromContext(ctx), entity.TenantMembershipStatusJoined).
		Order("tenant.name, tenant.id").
		Scan(&candidates).Error; err != nil {
		return nil, err
	}
	checker := permission.NewDatabaseChecker(db)
	teams := make([]WorkspaceTeam, 0, len(candidates))
	for _, team := range candidates {
		err := checker.CheckTenant(ctx, team.ID, permission.TenantMember)
		if errors.Is(err, permission.ErrMembershipNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if team.WorkspaceType == "" && team.ID == permission.UserIDFromContext(ctx) {
			team.WorkspaceType = entity.WorkspacePersonal
		}
		teams = append(teams, team)
	}
	return teams, nil
}

// CheckWorkspaceTeam verifies that the target is active and the user has joined it.
func (s *UserService) CheckWorkspaceTeam(ctx context.Context, tenantID string) error {
	return checkWorkspaceTeam(ctx, dao.DB, tenantID)
}

func checkWorkspaceTeam(ctx context.Context, db *gorm.DB, tenantID string) error {
	if err := permission.NewDatabaseChecker(db).CheckTenant(ctx, tenantID, permission.TenantMember); err != nil {
		return err
	}
	_, err := dao.NewTenantDAO().GetByID(ctx, db, tenantID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return permission.ErrMembershipNotFound
	}
	return err
}

func requireCurrentTenantID(ctx context.Context) (string, error) {
	userID := strings.TrimSpace(permission.UserIDFromContext(ctx))
	if userID == "" {
		return "", permission.ErrUnauthenticated
	}
	if tenantID := strings.TrimSpace(permission.TenantIDFromContext(ctx)); tenantID != "" {
		if err := permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantMember); err != nil {
			return "", err
		}
		return tenantID, nil
	}
	tenantID, handled, err := resolveDefaultTenantIDEE(ctx)
	if err != nil {
		return "", err
	}
	if handled {
		return tenantID, nil
	}
	return strings.TrimSpace(userID), nil
}
