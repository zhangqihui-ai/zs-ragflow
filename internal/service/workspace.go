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
	"time"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/server"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func isSharedWorkspace(ctx context.Context, tenantID string) (bool, error) {
	if dao.DB == nil || tenantID == "" {
		return false, nil
	}
	var tenant entity.Tenant
	err := dao.DB.WithContext(ctx).Select("workspace_type").Where("id = ?", tenantID).Limit(1).Find(&tenant).Error
	if err != nil && dao.DB.Migrator().HasTable(&entity.Tenant{}) {
		return false, err
	}
	return tenant.SharesResources(), nil
}

// CreateWorkspace creates a named enterprise workspace and its initial owner.
func (s *TenantService) CreateWorkspace(ctx context.Context, name, description string) (*WorkspaceTeam, error) {
	userID := permission.UserIDFromContext(ctx)
	if userID == "" {
		return nil, permission.ErrUnauthenticated
	}
	name = strings.TrimSpace(name)
	if err := common.ValidateNameRunes(name, common.TenantNameLimit); err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, err.Error())
	}

	status := string(entity.StatusValid)
	description = strings.TrimSpace(description)
	if err := common.ValidateNameRunes(description, 512); description != "" && err != nil {
		return nil, common.NewCodedError(common.CodeBadRequest, "空间描述最多 512 个字符。")
	}
	tenant := entity.Tenant{
		ID: common.GenerateToken(), Name: &name, WorkspaceType: entity.WorkspaceEnterprise,
		Description: description,
		Credit:      512, Status: &status, InviteEnabled: true,
	}
	err := dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dao.NewTenantDAO().Create(ctx, tx, &tenant); err != nil {
			return err
		}
		joinedAt := time.Now().UnixMilli()
		owner := entity.UserTenant{
			JoinedAt: &joinedAt,
			ID:       common.GenerateToken(), UserID: userID, TenantID: tenant.ID,
			Role: TenantRoleOwner, InvitedBy: userID, Status: &status,
		}
		if cfg := server.GetConfig(); cfg != nil {
			owner.LLMID = cfg.GetDefaultChatModel().Name
			owner.EmbdID = cfg.GetDefaultEmbeddingModel().Name
			owner.ASRID = cfg.GetDefaultASRModel().Name
			owner.Img2TxtID = cfg.GetDefaultVisionModel().Name
			owner.RerankID = cfg.GetDefaultRerankModel().Name
			tts, ocr := cfg.GetDefaultTTSModel().Name, cfg.GetDefaultOCRModel().Name
			owner.TTSID = &tts
			owner.OCRID = &ocr
		}
		if err := tx.Create(&owner).Error; err != nil {
			return err
		}
		fileID := common.GenerateToken()
		return tx.Create(&entity.File{
			ID: fileID, ParentID: fileID, TenantID: tenant.ID,
			UserID: userID, CreatedBy: userID, Name: "/", Type: "folder",
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return &WorkspaceTeam{ID: tenant.ID, Name: name, Description: description, CreateTime: tenant.CreateTime,
		StorageQuotaBytes: tenant.StorageQuotaBytes, WorkspaceType: tenant.WorkspaceType, Role: TenantRoleOwner}, nil
}

// UpdateWorkspace changes the workspace description and, for teams, its name.
func (s *TenantService) UpdateWorkspace(ctx context.Context, tenantID string, name, description *string) error {
	updates := map[string]interface{}{}
	if name != nil {
		value := strings.TrimSpace(*name)
		if err := common.ValidateNameRunes(value, common.TenantNameLimit); err != nil {
			return common.NewCodedError(common.CodeBadRequest, err.Error())
		}
		updates["name"] = value
	}
	if description != nil {
		value := strings.TrimSpace(*description)
		if err := common.ValidateNameRunes(value, 512); value != "" && err != nil {
			return common.NewCodedError(common.CodeBadRequest, "空间描述最多 512 个字符。")
		}
		updates["description"] = value
	}
	if len(updates) == 0 {
		return common.NewCodedError(common.CodeBadRequest, "请输入要修改的空间信息。")
	}
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		return dao.NewTenantDAO().Update(ctx, tx, tenantID, updates)
	})
}

func (s *TenantService) SetWorkspaceStorageQuota(ctx context.Context, tenantID string, quotaBytes int64) error {
	if quotaBytes <= 0 {
		return common.NewCodedError(common.CodeBadRequest, "存储配额必须大于 0。")
	}
	userID := permission.UserIDFromContext(ctx)
	if userID == "" {
		return permission.ErrUnauthenticated
	}
	user, err := dao.NewUserDAO().GetByID(ctx, dao.DB, userID)
	if err != nil {
		return err
	}
	if user.IsSuperuser == nil || !*user.IsSuperuser {
		return common.NewCodedError(common.CodeForbidden, "仅平台超级管理员可调整空间存储配额。")
	}
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		return dao.NewTenantDAO().Update(ctx, tx, tenantID, map[string]interface{}{"storage_quota_bytes": quotaBytes})
	})
}

// ArchiveWorkspace deactivates an enterprise workspace and retains its data.
func (s *TenantService) ArchiveWorkspace(ctx context.Context, tenantID string) error {
	return withManagedWorkspace(ctx, tenantID, permission.TenantOwner, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&entity.Knowledgebase{}).Where("tenant_id = ? AND status = ?", tenantID, string(entity.StatusValid)).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return common.NewCodedError(common.CodeConflict, "请先删除空间内的全部知识库，再归档。")
		}
		return dao.NewTenantDAO().Update(ctx, tx, tenantID, map[string]interface{}{"status": string(entity.StatusInvalid)})
	})
}

type workspaceDatasetRecipient struct {
	UserID   string `json:"user_id"`
	Nickname string `json:"nickname"`
	Email    string `json:"email"`
}

type WorkspaceLeaveDetails struct {
	UserID              string                      `json:"user_id"`
	PrivateDatasetCount int64                       `json:"private_dataset_count"`
	GrantCount          int64                       `json:"grant_count,omitempty"`
	Recipients          []workspaceDatasetRecipient `json:"recipients"`
}

// WorkspaceLeaveDetails returns the caller's or target member's private dataset count and eligible recipients.
func (s *TenantService) WorkspaceLeaveDetails(ctx context.Context, tenantID string, target ...string) (*WorkspaceLeaveDetails, error) {
	targetUserID := ""
	if len(target) > 0 {
		targetUserID = target[0]
	}
	return s.WorkspaceMemberRemovalDetails(ctx, tenantID, targetUserID)
}

// WorkspaceMemberRemovalDetails returns the target member's private dataset count,
// explicit resource grant count, and eligible workspace recipients for handover.
func (s *TenantService) WorkspaceMemberRemovalDetails(ctx context.Context, tenantID, targetUserID string) (*WorkspaceLeaveDetails, error) {
	callerID := permission.UserIDFromContext(ctx)
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		targetUserID = callerID
	}
	self := targetUserID == callerID
	if !self {
		if err := permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantAdmin); err != nil {
			return nil, err
		}
	}
	members, _, err := s.ListWorkspaceMembers(ctx, tenantID, WorkspaceMemberFilter{}, 0, 0)
	if err != nil {
		return nil, err
	}
	details := &WorkspaceLeaveDetails{UserID: targetUserID, Recipients: make([]workspaceDatasetRecipient, 0, len(members))}
	foundTarget := false
	for _, member := range members {
		if member.UserID == targetUserID {
			foundTarget = true
			baseRole := member.BaseRole
			if baseRole == "" {
				baseRole = member.Role
			}
			if baseRole == TenantRoleOwner {
				if self {
					return nil, common.NewCodedError(common.CodeBadRequest, "空间所有者不能退出空间。")
				}
				return nil, common.NewCodedError(common.CodeBadRequest, "不能移出空间所有者。")
			}
			if !self && baseRole == TenantRoleAdmin {
				if err := permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
					return nil, err
				}
			}
			continue
		}
		if member.Role != TenantRoleViewer && member.Status == entity.TenantMembershipStatusJoined && member.IsActive == string(entity.StatusValid) {
			details.Recipients = append(details.Recipients, workspaceDatasetRecipient{UserID: member.UserID, Nickname: member.Nickname, Email: member.Email})
		}
	}
	if !foundTarget {
		return nil, permission.ErrMembershipNotFound
	}
	db := dao.DB.WithContext(ctx)
	if err := privateWorkspaceDatasets(db, tenantID, targetUserID).Count(&details.PrivateDatasetCount).Error; err != nil {
		return nil, err
	}
	if db.Migrator().HasTable(&entity.ResourceGrant{}) {
		if err := db.Model(&entity.ResourceGrant{}).
			Where("tenant_id = ? AND subject_type = ? AND subject_id = ?", tenantID, entity.GrantSubjectUser, targetUserID).
			Count(&details.GrantCount).Error; err != nil {
			return nil, err
		}
	}
	return details, nil
}

func privateWorkspaceDatasets(db *gorm.DB, tenantID, userID string) *gorm.DB {
	return db.Model(&entity.Knowledgebase{}).
		Where("tenant_id = ? AND created_by = ? AND status = ? AND permission = ?", tenantID, userID, entity.StatusValid, entity.TenantPermissionMe)
}

func transferPrivateDatasets(ctx context.Context, tx *gorm.DB, tenantID, userID, recipientID string) (int64, error) {
	if recipientID == "" {
		var count int64
		if err := privateWorkspaceDatasets(tx, tenantID, userID).Count(&count).Error; err != nil {
			return 0, err
		}
		if count > 0 {
			return 0, common.NewCodedError(common.CodeConflict, "请先选择一位空间成员，转交该空间内的个人知识库后再退出。")
		}
		return 0, nil
	}

	invalidRecipient := common.NewCodedError(common.CodeBadRequest, "请选择空间内的其他正式成员接收个人知识库。")
	if role, err := permission.WorkspaceRole(ctx, tx, recipientID, tenantID); err != nil || role == permission.RoleViewer {
		return 0, invalidRecipient
	}
	if recipientID == userID {
		return 0, invalidRecipient
	}
	recipientCtx := permission.WithIdentity(ctx, recipientID, tenantID)
	if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(recipientCtx, tenantID, permission.TenantMember); err != nil {
		if errors.Is(err, permission.ErrMembershipNotFound) || errors.Is(err, permission.ErrPermissionDenied) {
			return 0, invalidRecipient
		}
		return 0, err
	}
	user, err := dao.NewUserDAO().GetByID(ctx, tx, recipientID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (user.IsActive == "0" || user.Status == nil || *user.Status != string(entity.StatusValid))) {
		return 0, invalidRecipient
	}
	if err != nil {
		return 0, err
	}

	var kbIDs []string
	if err := privateWorkspaceDatasets(tx, tenantID, userID).Pluck("id", &kbIDs).Error; err != nil {
		return 0, err
	}
	if len(kbIDs) == 0 {
		return 0, nil
	}
	result := privateWorkspaceDatasets(tx, tenantID, userID).
		Updates(map[string]interface{}{"created_by": recipientID, "user_id": recipientID})
	if result.Error != nil {
		return 0, result.Error
	}
	if tx.Migrator().HasTable(&entity.ResourceGrant{}) {
		if err := tx.Where("tenant_id = ? AND resource_kind = ? AND resource_id IN ?", tenantID, string(permission.ResourceKindDataset), kbIDs).
			Delete(&entity.ResourceGrant{}).Error; err != nil {
			return 0, err
		}
		for _, kbID := range kbIDs {
			grant := entity.ResourceGrant{
				ID:             common.GenerateToken(),
				TenantID:       tenantID,
				ResourceKind:   string(permission.ResourceKindDataset),
				ResourceID:     kbID,
				SubjectType:    entity.GrantSubjectUser,
				SubjectID:      recipientID,
				PermissionMask: permission.ResourcePermissionOwner,
				GrantedBy:      permission.UserIDFromContext(ctx),
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "resource_kind"}, {Name: "resource_id"}, {Name: "subject_type"}, {Name: "subject_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"permission_mask", "granted_by"}),
			}).Create(&grant).Error; err != nil {
				return 0, err
			}
		}
	}
	return result.RowsAffected, nil
}

// SetWorkspaceMemberRole changes an active member's role or transfers ownership.
func (s *TenantService) SetWorkspaceMemberRole(ctx context.Context, tenantID, targetUserID, role string) error {
	role = strings.TrimSpace(role)
	if role == "editor" {
		role = TenantRoleNormal
	}
	if role == "" {
		return common.NewCodedError(common.CodeBadRequest, "invalid workspace member role")
	}
	return withManagedWorkspace(ctx, tenantID, permission.TenantAdmin, func(tx *gorm.DB) error {
		storedRole, newBaseRole, err := resolveAssignableWorkspaceRole(tx, tenantID, role, true)
		if err != nil {
			return err
		}
		var target entity.UserTenant
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND user_id = ? AND status = ?", tenantID, targetUserID, entity.TenantMembershipStatusJoined).
			Take(&target).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return permission.ErrMembershipNotFound
		}
		if err != nil {
			return err
		}
		targetBaseRole, err := resolveEffectiveBaseRole(tx, tenantID, target.Role)
		if err != nil {
			return err
		}
		if newBaseRole == TenantRoleOwner || newBaseRole == TenantRoleAdmin || targetBaseRole == TenantRoleAdmin {
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
				return err
			}
		}
		if target.Role == storedRole {
			return nil
		}
		if targetBaseRole == TenantRoleOwner {
			return common.NewCodedError(common.CodeConflict, "transfer ownership to another member first")
		}
		updates := map[string]interface{}{"role": storedRole}
		if storedRole == TenantRoleOwner {
			var owner entity.UserTenant
			if err := tx.Where("tenant_id = ? AND role = ? AND status=?", tenantID, TenantRoleOwner, entity.TenantMembershipStatusJoined).
				Take(&owner).Error; err != nil {
				return err
			}
			for _, name := range defaultModelTypeNames {
				legacyField, idField, modelType, _ := defaultModelFields(name)
				modelName, modelID := defaultModelRefs(&owner, modelType)
				updates[legacyField] = modelName
				updates[idField] = nil
				if modelID != "" {
					updates[idField] = modelID
				}
			}
			if err := tx.Model(&owner).Update("role", TenantRoleAdmin).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&target).Updates(updates).Error; err != nil {
			return err
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.member.role_changed", "tenant_membership", target.ID, "", "", "update", 0, 0, target.Role, storedRole)
	})
}

func withManagedWorkspace(ctx context.Context, tenantID string, requirement permission.TenantRequirement, update func(*gorm.DB) error) error {
	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var tenant entity.Tenant
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND workspace_type = ? AND status = ?", tenantID, entity.WorkspaceEnterprise, string(entity.StatusValid)).
			Take(&tenant).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return permission.ErrResourceNotFound
		}
		if err != nil {
			return err
		}
		if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, requirement); err != nil {
			return err
		}
		return update(tx)
	})
}

// releaseMembershipResources runs under the tenant lock and after private handover.
func releaseMembershipResources(tx *gorm.DB, tenantID, userID string) error {
	grants := tx.Migrator().HasTable(&entity.ResourceGrant{})
	if grants {
		if err := tx.Where("tenant_id=? AND subject_type=? AND subject_id=?", tenantID, entity.GrantSubjectUser, userID).Delete(&entity.ResourceGrant{}).Error; err != nil {
			return err
		}
	}
	if tx.Migrator().HasTable(&entity.APIToken{}) {
		if err := tx.Where("tenant_id=? AND user_id=?", tenantID, userID).Delete(&entity.APIToken{}).Error; err != nil {
			return err
		}
	}
	return nil
}
