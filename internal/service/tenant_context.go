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
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	WorkspaceType        string `json:"workspace_type"`
	Role                 string `json:"role"`
	RoleID               string `json:"role_id,omitempty"`
	RoleName             string `json:"role_name,omitempty"`
	DepartmentName       string `json:"department_name,omitempty"`
	ParentDepartmentName string `json:"parent_department_name,omitempty"`
	Description          string `json:"description,omitempty"`
	CreateTime           *int64 `json:"create_time,omitempty"`
	StorageQuotaBytes    int64  `json:"storage_quota_bytes,omitempty"`
	StorageUsedBytes     int64  `json:"storage_used_bytes"`
	MemberCount          int64  `json:"member_count"`
	PendingCount         int64  `json:"pending_count,omitempty"`
	RequestedCount       int64  `json:"requested_count,omitempty"`
	DatasetCount         int64  `json:"dataset_count"`
}

// WorkspaceTeams lists the user's active teams and identifies the current team.
func (s *UserService) WorkspaceTeams(ctx context.Context) (string, []WorkspaceTeam, error) {
	currentID := permission.TenantIDFromContext(ctx)
	if selected := permission.WorkspaceTeamFromContext(ctx); selected != "" {
		currentID = selected
	}
	userID := permission.UserIDFromContext(ctx)
	if isActiveSuperuser(ctx, dao.DB, userID) {
		teams, err := listAllEnterpriseWorkspaces(ctx, dao.DB)
		if err != nil {
			return "", nil, err
		}
		matched := false
		for _, team := range teams {
			if team.ID == currentID {
				matched = true
				break
			}
		}
		if !matched && len(teams) > 0 {
			currentID = teams[0].ID
		}
		return currentID, teams, nil
	}
	if permission.HasManagementAccess(ctx, userID, currentID) {
		var t entity.Tenant
		if err := dao.DB.WithContext(ctx).Where("id=?", currentID).Take(&t).Error; err != nil {
			return "", nil, err
		}
		team := WorkspaceTeam{ID: t.ID, WorkspaceType: t.WorkspaceType, Role: "owner", StorageQuotaBytes: t.StorageQuotaBytes, Description: t.Description}
		if t.Name != nil {
			team.Name = *t.Name
		}
		team.CreateTime = t.CreateTime
		if err := dao.DB.WithContext(ctx).Model(&entity.UserTenant{}).Where("tenant_id=? AND status=?", currentID, entity.TenantMembershipStatusJoined).Count(&team.MemberCount).Error; err != nil {
			return "", nil, err
		}
		usage, err := dao.ListWorkspaceStorage(ctx, dao.DB, []string{currentID})
		if err != nil {
			return "", nil, err
		}
		if len(usage) > 0 {
			team.StorageUsedBytes = usage[0].UsedBytes
			team.DatasetCount = usage[0].DatasetCount
		}
		return currentID, []WorkspaceTeam{team}, nil
	}
	teams, err := listWorkspaceTeams(ctx, dao.DB)
	return currentID, teams, err
}

func isActiveSuperuser(ctx context.Context, db *gorm.DB, userID string) bool {
	if db == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	var user entity.User
	err := db.WithContext(ctx).
		Select("is_superuser", "is_active", "status").
		Where("id = ?", userID).
		Take(&user).Error
	if err != nil {
		return false
	}
	return user.IsSuperuser != nil && *user.IsSuperuser &&
		user.IsActive == "1" &&
		user.Status != nil && *user.Status == string(entity.StatusValid)
}

func listAllEnterpriseWorkspaces(ctx context.Context, db *gorm.DB) ([]WorkspaceTeam, error) {
	var tenants []entity.Tenant
	if err := db.WithContext(ctx).
		Select("id", "name", "workspace_type", "description", "create_time", "storage_quota_bytes").
		Where("workspace_type = ? AND status = ?", entity.WorkspaceEnterprise, string(entity.StatusValid)).
		Order("name, id").
		Find(&tenants).Error; err != nil {
		return nil, err
	}
	teams := make([]WorkspaceTeam, 0, len(tenants))
	ids := make([]string, 0, len(tenants))
	for _, t := range tenants {
		name := ""
		if t.Name != nil {
			name = *t.Name
		}
		teams = append(teams, WorkspaceTeam{
			ID:                t.ID,
			Name:              name,
			WorkspaceType:     t.WorkspaceType,
			Role:              TenantRoleOwner,
			Description:       t.Description,
			CreateTime:        t.CreateTime,
			StorageQuotaBytes: t.StorageQuotaBytes,
		})
		ids = append(ids, t.ID)
	}
	if len(ids) == 0 {
		return teams, nil
	}
	var counts []struct {
		TenantID, Status string
		Total            int64
	}
	if err := db.WithContext(ctx).Model(&entity.UserTenant{}).Select("tenant_id, status, count(*) AS total").
		Where("tenant_id IN ? AND status IN ?", ids, []string{entity.TenantMembershipStatusJoined, entity.TenantMembershipStatusInvited, entity.TenantMembershipStatusRequested}).
		Group("tenant_id, status").Scan(&counts).Error; err != nil {
		return nil, err
	}
	byTeam := make(map[string]*WorkspaceTeam, len(teams))
	for i := range teams {
		byTeam[teams[i].ID] = &teams[i]
	}
	for _, count := range counts {
		team := byTeam[count.TenantID]
		if team == nil {
			continue
		}
		switch count.Status {
		case entity.TenantMembershipStatusJoined:
			team.MemberCount = count.Total
		case entity.TenantMembershipStatusInvited:
			team.PendingCount = count.Total
		default:
			team.RequestedCount = count.Total
		}
	}
	usage, err := dao.ListWorkspaceStorage(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]dao.WorkspaceStorage, len(usage))
	for _, row := range usage {
		byID[row.TenantID] = row
	}
	for i := range teams {
		row := byID[teams[i].ID]
		teams[i].StorageUsedBytes, teams[i].DatasetCount = row.UsedBytes, row.DatasetCount
	}
	return teams, nil
}

func listWorkspaceTeams(ctx context.Context, db *gorm.DB) ([]WorkspaceTeam, error) {
	var candidates []WorkspaceTeam
	if err := db.WithContext(ctx).Model(&entity.Tenant{}).
		Select("tenant.id, tenant.name, tenant.workspace_type, tenant.description, tenant.create_time, tenant.storage_quota_bytes, user_tenant.role, COALESCE(workspace_department.name, '') AS department_name, COALESCE(parent_dept.name, '') AS parent_department_name").
		Joins("JOIN user_tenant ON user_tenant.tenant_id = tenant.id").
		Joins("LEFT JOIN workspace_department ON workspace_department.id = user_tenant.workspace_department_id AND workspace_department.tenant_id = tenant.id AND tenant.workspace_type = ?", entity.WorkspaceEnterprise).
		Joins("LEFT JOIN workspace_department AS parent_dept ON parent_dept.id = workspace_department.parent_id AND parent_dept.tenant_id = tenant.id").
		Where("tenant.workspace_type = ?", entity.WorkspaceEnterprise).
		Where("tenant.status = ? AND user_tenant.user_id = ? AND user_tenant.status = ?",
			string(entity.StatusValid), permission.UserIDFromContext(ctx), entity.TenantMembershipStatusJoined).
		Order("tenant.name, tenant.id").
		Scan(&candidates).Error; err != nil {
		return nil, err
	}
	checker := permission.NewDatabaseChecker(db)
	teams := make([]WorkspaceTeam, 0, len(candidates))
	ids := make([]string, 0, len(candidates))
	hasTenantRoleTable := db.Migrator().HasTable(&entity.TenantRole{})
	for _, team := range candidates {
		err := checker.CheckTenant(ctx, team.ID, permission.TenantMember)
		if errors.Is(err, permission.ErrMembershipNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if hasTenantRoleTable && team.Role != TenantRoleOwner && team.Role != TenantRoleAdmin && team.Role != TenantRoleNormal && team.Role != TenantRoleViewer {
			var tr entity.TenantRole
			if err := db.WithContext(ctx).Select("id", "name", "base_role").
				Where("tenant_id = ? AND id = ?", team.ID, team.Role).Take(&tr).Error; err == nil {
				team.RoleID = tr.ID
				team.RoleName = tr.Name
				team.Role = tr.BaseRole
			}
		}
		teams = append(teams, team)
		ids = append(ids, team.ID)
	}
	if len(ids) == 0 {
		return teams, nil
	}
	var counts []struct {
		TenantID, Status string
		Total            int64
	}
	if err := db.WithContext(ctx).Model(&entity.UserTenant{}).Select("tenant_id, status, count(*) AS total").
		Where("tenant_id IN ? AND status IN ?", ids, []string{entity.TenantMembershipStatusJoined, entity.TenantMembershipStatusInvited, entity.TenantMembershipStatusRequested}).
		Group("tenant_id, status").Scan(&counts).Error; err != nil {
		return nil, err
	}
	byTeam := make(map[string]*WorkspaceTeam, len(teams))
	for i := range teams {
		byTeam[teams[i].ID] = &teams[i]
	}
	for _, count := range counts {
		team := byTeam[count.TenantID]
		if count.Status == entity.TenantMembershipStatusJoined {
			team.MemberCount = count.Total
		} else if team.Role == TenantRoleOwner || team.Role == TenantRoleAdmin {
			if count.Status == entity.TenantMembershipStatusInvited {
				team.PendingCount = count.Total
			} else {
				team.RequestedCount = count.Total
			}
		}
	}
	usage, err := dao.ListWorkspaceStorage(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]dao.WorkspaceStorage, len(usage))
	for _, row := range usage {
		byID[row.TenantID] = row
	}
	for i := range teams {
		row := byID[teams[i].ID]
		teams[i].StorageUsedBytes, teams[i].DatasetCount = row.UsedBytes, row.DatasetCount
	}
	return teams, nil
}

// CheckWorkspaceTeam verifies that the target is active and the user has joined it.
func (s *UserService) CheckWorkspaceTeam(ctx context.Context, tenantID string) error {
	return checkWorkspaceTeam(ctx, dao.DB, tenantID)
}

func checkWorkspaceTeam(ctx context.Context, db *gorm.DB, tenantID string) error {
	_, err := workspaceRole(ctx, db, permission.UserIDFromContext(ctx), tenantID)
	return err
}

func workspaceRole(ctx context.Context, db *gorm.DB, userID, tenantID string) (permission.TenantRole, error) {
	member, err := workspaceMembership(ctx, db, userID, tenantID)
	if err != nil {
		return "", err
	}
	return member.Role, nil
}

func workspaceMembership(ctx context.Context, db *gorm.DB, userID, tenantID string) (*permission.Membership, error) {
	if isActiveSuperuser(ctx, db, userID) {
		tenant, err := dao.NewTenantDAO().GetByID(ctx, db, tenantID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, permission.ErrMembershipNotFound
		}
		if err != nil {
			return nil, err
		}
		if tenant.WorkspaceType != entity.WorkspaceEnterprise || tenant.Status == nil || *tenant.Status != string(entity.StatusValid) {
			return nil, permission.ErrMembershipNotFound
		}
		return &permission.Membership{
			UserID:   userID,
			TenantID: tenantID,
			Role:     permission.RoleOwner,
			Active:   true,
		}, nil
	}
	member, err := permission.WorkspaceMembership(ctx, db, userID, tenantID)
	if err != nil {
		return nil, err
	}
	tenant, err := dao.NewTenantDAO().GetByID(ctx, db, tenantID)
	if err == nil && tenant.WorkspaceType != entity.WorkspaceEnterprise {
		return nil, permission.ErrMembershipNotFound
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, permission.ErrMembershipNotFound
	}
	return member, err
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
	return "", permission.ErrMembershipNotFound
}
