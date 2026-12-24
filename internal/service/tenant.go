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

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ragflow/internal/audit"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/engine"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"
	"ragflow/internal/service/billing"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TenantService tenant service
type TenantService struct {
	userTenantDAO *dao.UserTenantDAO
	userDAO       *dao.UserDAO
	kbDAO         *dao.KnowledgebaseDAO
	docEngine     engine.DocEngine
}

type tenantInviteRole struct {
	value    string
	roleID   *int32
	roleName string
}

// tenantMemberPermission keeps community membership policy in shared code and
// lets Enterprise apply its Tenant permission grants through the EE hook.
func tenantMemberPermission(ctx context.Context, db *gorm.DB, tenantID string, required int32) (*entity.UserTenant, int32, error) {
	userID := permission.UserIDFromContext(ctx)
	membership, mask, handled, err := tenantMemberPermissionEE(ctx, db, tenantID, required)
	if err != nil || handled {
		return membership, mask, err
	}

	requirement := permission.TenantMember
	if required != 0 {
		requirement = permission.TenantOwner
		sharedWorkspace, err := isSharedWorkspace(ctx, tenantID)
		if err != nil {
			return nil, 0, err
		}
		if sharedWorkspace {
			if _, err := dao.NewTenantDAO().GetByID(ctx, db, tenantID); err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil, 0, permission.ErrMembershipNotFound
				}
				return nil, 0, err
			}
			requirement = permission.TenantAdmin
		}
	}
	checker := permission.NewDatabaseChecker(db)
	if err := checker.CheckTenant(ctx, tenantID, requirement); err != nil {
		return nil, 0, err
	}
	var communityMembership entity.UserTenant
	if err := db.WithContext(ctx).
		Where("user_id = ? AND tenant_id = ? AND status = ?", userID, tenantID, string(entity.StatusValid)).
		Take(&communityMembership).Error; err != nil {
		return nil, 0, err
	}
	return &communityMembership, 0, nil
}

func tenantRoleErrorCode(err error) common.ErrorCode {
	var coded *common.CodedError
	if errors.As(err, &coded) {
		return coded.Code
	}
	code, _ := permissionresponse.Normalize(err)
	return code
}

func recordTenantPermissionChange(ctx context.Context, tx *gorm.DB, tenantID, eventType, targetType, targetID, resourceType, resourceID, actionType string, beforePermission, afterPermission int32, beforeData, afterData interface{}) error {
	if client := audit.Default(); client != nil {
		actorID := permission.UserIDFromContext(ctx)
		var actorEmail string
		if actorID != "" && tx != nil {
			var u entity.User
			if err := tx.Select("email").Where("id = ?", actorID).Limit(1).Find(&u).Error; err == nil {
				actorEmail = u.Email
			}
		}
		beforeBytes, _ := json.Marshal(beforeData)
		afterBytes, _ := json.Marshal(afterData)
		category := "tenant"
		switch {
		case strings.HasPrefix(eventType, "resource."):
			category = "resource_grant"
		case strings.HasPrefix(eventType, "tenant.role."):
			category = "role"
		case strings.HasPrefix(eventType, "department."):
			category = "department"
		case strings.HasPrefix(eventType, "tenant.member.") || strings.HasPrefix(eventType, "tenant.invitation."):
			category = "member"
		}
		ev := audit.PermissionAuditEvent{
			TenantID:         tenantID,
			EventType:        eventType,
			Category:         category,
			ActorUserID:      actorID,
			ActorEmail:       actorEmail,
			TargetType:       targetType,
			TargetID:         targetID,
			ResourceKind:     resourceType,
			ResourceID:       resourceID,
			ActionType:       actionType,
			BeforePermission: beforePermission,
			AfterPermission:  afterPermission,
			BeforeJSON:       string(beforeBytes),
			AfterJSON:        string(afterBytes),
		}
		go func(event audit.PermissionAuditEvent) {
			wCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := client.WritePermissionEvent(wCtx, event); err != nil {
				common.Warn("failed to write permission audit event to ClickHouse", zap.String("event_type", event.EventType), zap.Error(err))
			}
		}(ev)
	}
	return recordTenantPermissionChangeEE(ctx, tx, tenantID, eventType, targetType, targetID, resourceType, resourceID, actionType, beforePermission, afterPermission, beforeData, afterData)
}

func resolveTenantInviteRole(tx *gorm.DB, tenantID string) (tenantInviteRole, error) {
	role, handled, err := resolveTenantInviteRoleEE(tx, tenantID)
	if err != nil || handled {
		return role, err
	}
	if tx != nil && tx.Migrator().HasTable(&entity.TenantRole{}) {
		var defaultRole entity.TenantRole
		err := tx.Select("id", "name", "base_role", "is_builtin").
			Where("tenant_id = ? AND is_default = ?", tenantID, true).
			Order("is_builtin ASC, id ASC").
			Take(&defaultRole).Error
		if err == nil {
			base := strings.TrimSpace(defaultRole.BaseRole)
			if base == TenantRoleAdmin || base == TenantRoleNormal || base == TenantRoleViewer {
				value := defaultRole.ID
				if defaultRole.IsBuiltin {
					value = base
				}
				return tenantInviteRole{value: value, roleName: defaultRole.Name}, nil
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return tenantInviteRole{}, err
		}
	}
	return tenantInviteRole{value: TenantRoleNormal}, nil
}

func (s *TenantService) checkTenantInviteEnabled(ctx context.Context, tenantID string) (common.ErrorCode, error) {
	code, handled, err := s.checkTenantInviteEnabledEE(ctx, tenantID)
	if err != nil || handled {
		return code, err
	}
	return common.CodeSuccess, nil
}

// NewTenantService create tenant service
func NewTenantService() *TenantService {
	return &TenantService{
		userTenantDAO: dao.NewUserTenantDAO(),
		userDAO:       dao.NewUserDAO(),
		kbDAO:         dao.NewKnowledgebaseDAO(),
		docEngine:     engine.Get(),
	}
}

// TenantListItem tenant list item response
type TenantListItem struct {
	TenantID     string  `json:"tenant_id"`
	Role         string  `json:"role"`
	Status       string  `json:"status"`
	Nickname     string  `json:"nickname"`
	Email        string  `json:"email"`
	Avatar       string  `json:"avatar"`
	UpdateDate   string  `json:"update_date"`
	DeltaSeconds float64 `json:"delta_seconds"`
}

// GetTenantList get tenant list for a user
func (s *TenantService) GetTenantList(ctx context.Context) ([]*TenantListItem, error) {
	userID := permission.UserIDFromContext(ctx)
	tenants, err := s.userTenantDAO.GetTenantsByUserID(ctx, dao.DB, userID)
	if err != nil {
		return nil, err
	}

	result := make([]*TenantListItem, len(tenants))

	for i, t := range tenants {
		// Parse update_date and calculate delta_seconds
		var deltaSeconds float64
		if t.UpdateDate != "" {
			deltaSeconds, err = common.DeltaSeconds(t.UpdateDate)
			if err != nil {
				return nil, err
			}
		}

		result[i] = &TenantListItem{
			TenantID:     t.TenantID,
			Role:         t.Role,
			Status:       t.Status,
			Nickname:     t.Nickname,
			Email:        t.Email,
			Avatar:       t.Avatar,
			UpdateDate:   t.UpdateDate,
			DeltaSeconds: deltaSeconds,
		}
	}

	return result, nil
}

// CreateMetadataStore creates the metadata store for a tenant
func (s *TenantService) CreateMetadataStore(ctx context.Context, tenantID string) (common.ErrorCode, error) {
	// Call document engine to create doc meta table
	err := s.docEngine.CreateMetadataStore(ctx, tenantID)
	if err != nil {
		return common.CodeServerError, fmt.Errorf("failed to create metadata table: %w", err)
	}

	return common.CodeSuccess, nil
}

// DeleteMetadataStore deletes the metadata store for a tenant
func (s *TenantService) DeleteMetadataStore(ctx context.Context, tenantID string) (common.ErrorCode, error) {
	// Call document engine to delete doc meta table
	err := s.docEngine.DropMetadataStore(ctx, tenantID)
	if err != nil {
		return common.CodeServerError, fmt.Errorf("failed to delete doc meta table: %w", err)
	}

	return common.CodeSuccess, nil
}

// CreateDatasetTableRequest represents the request for creating a dataset table
type CreateDatasetTableRequest struct {
	KBID       string `json:"kb_id" binding:"required"`
	VectorSize int    `json:"vector_size" binding:"required"`
	ParserID   string `json:"parser_id,omitempty"`
}

// CreateChunkStoreResponse represents the response for creating a chunk store
type CreateChunkStoreResponse struct {
	KBID       string `json:"kb_id"`
	TableName  string `json:"table_name"`
	VectorSize int    `json:"vector_size"`
}

// CreateChunkStore creates a chunk store in the document engine for a knowledge base
func (s *TenantService) CreateChunkStore(ctx context.Context, req *CreateDatasetTableRequest) (*CreateChunkStoreResponse, common.ErrorCode, error) {
	if req == nil {
		return nil, common.CodeDataError, fmt.Errorf("request is required")
	}
	// Get KB to find tenant_id for building table name
	kb, err := s.kbDAO.GetByID(ctx, dao.DB, req.KBID)
	if err != nil {
		if dao.IsNotFoundErr(err) {
			return nil, common.CodeDataError, fmt.Errorf("knowledge base not found: %s", req.KBID)
		}
		return nil, common.CodeServerError, fmt.Errorf("failed to query knowledge base %s: %w", req.KBID, err)
	}

	// vector_size is required
	vecSize := req.VectorSize
	if vecSize <= 0 {
		return nil, common.CodeDataError, fmt.Errorf("vector_size must be positive")
	}

	// Build table name prefix: ragflow_<tenant_id>
	tableName := fmt.Sprintf("ragflow_%s", kb.TenantID)

	// The dataset language picks the fulltext analyzer on engines that fix it at
	// index creation, so it has to travel with the table, not the query.
	language := ""
	if kb.Language != nil {
		language = *kb.Language
	}

	// Call document engine to create table
	// Full table name will be built as "{tableName}_{kb_id}"
	err = s.docEngine.CreateChunkStore(ctx, tableName, req.KBID, vecSize, req.ParserID, language)
	if err != nil {
		return nil, common.CodeServerError, fmt.Errorf("failed to create dataset: %w", err)
	}

	return &CreateChunkStoreResponse{
		KBID:       req.KBID,
		TableName:  tableName,
		VectorSize: vecSize,
	}, common.CodeSuccess, nil
}

// DeleteChunkStore deletes the chunk store in the document engine for a knowledge base
func (s *TenantService) DeleteChunkStore(ctx context.Context, kbID string) (common.ErrorCode, error) {
	// Get KB to find tenant_id for building table name
	kb, err := s.kbDAO.GetByID(ctx, dao.DB, kbID)
	if err != nil {
		if dao.IsNotFoundErr(err) {
			return common.CodeDataError, fmt.Errorf("knowledge base not found: %s", kbID)
		}
		return common.CodeServerError, fmt.Errorf("failed to query knowledge base %s: %w", kbID, err)
	}

	// Call document engine to delete table
	err = s.docEngine.DropChunkStore(ctx, fmt.Sprintf("ragflow_%s", kb.TenantID), kbID)
	if err != nil {
		return common.CodeServerError, fmt.Errorf("failed to delete table: %w", err)
	}

	return common.CodeSuccess, nil
}

// Tenant member role constants.
const (
	TenantRoleOwner  = "owner"
	TenantRoleNormal = "normal"
	TenantRoleAdmin  = "admin"
	TenantRoleViewer = "viewer"
)

// TenantMemberResponse is one entry in the member list response.
type TenantMemberResponse struct {
	JoinedAt        *int64  `json:"joined_at,omitempty"`
	IsSelf          bool     `json:"is_self,omitempty"`
	DepartmentID    *string  `json:"department_id"`
	DepartmentIDs   []string `json:"department_ids,omitempty"`
	ID              string   `json:"id"`
	UserID          string   `json:"user_id"`
	Role            string   `json:"role"`
	BaseRole        string   `json:"base_role,omitempty"`
	RoleName        string   `json:"role_name,omitempty"`
	Status          string   `json:"status"`
	Nickname        string  `json:"nickname"`
	Email           string  `json:"email"`
	Avatar          string  `json:"avatar"`
	IsAuthenticated bool    `json:"is_authenticated"`
	IsActive        string  `json:"is_active"`
	IsAnonymous     bool    `json:"is_anonymous"`
	IsSuperuser     bool    `json:"is_superuser"`
	UpdateDate      string  `json:"update_date"`
	DeltaSeconds    float64 `json:"delta_seconds"`
}

// ListMembers returns members of the requested workspace.
func (s *TenantService) ListMembers(ctx context.Context, tenantID string) ([]*TenantMemberResponse, common.ErrorCode, error) {
	sharedWorkspace, err := isSharedWorkspace(ctx, tenantID)
	if err != nil {
		return nil, common.CodeServerError, err
	}
	if sharedWorkspace {
		members, _, err := s.ListWorkspaceMembers(ctx, tenantID, WorkspaceMemberFilter{}, 0, 0)
		if err != nil {
			return nil, tenantRoleErrorCode(err), err
		}
		return members, common.CodeSuccess, nil
	}
	if _, _, err := tenantMemberPermission(ctx, dao.DB.WithContext(ctx), tenantID, entity.TenantPermissionManageMembers); err != nil {
		return nil, tenantRoleErrorCode(err), err
	}
	rows, err := s.userTenantDAO.GetMembersByTenantID(ctx, dao.DB, tenantID)
	if err != nil {
		return nil, common.CodeServerError, err
	}
	result := make([]*TenantMemberResponse, 0, len(rows))
	canManage := permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantAdmin) == nil
	for _, r := range rows {
		if !canManage && r.Status != entity.TenantMembershipStatusJoined {
			continue
		}
		result = append(result, tenantMemberFromRow(r))
	}
	return result, common.CodeSuccess, nil
}

func tenantMemberFromRow(r *dao.TenantMemberItem) *TenantMemberResponse {
	delta, _ := common.DeltaSeconds(r.UpdateDate)
	return &TenantMemberResponse{
		JoinedAt: r.JoinedAt, DepartmentID: r.DepartmentID,
		ID:              r.ID,
		UserID:          r.UserID,
		Role:            r.Role,
		Status:          r.Status,
		Nickname:        r.Nickname,
		Email:           r.Email,
		Avatar:          r.Avatar,
		IsAuthenticated: r.IsAuthenticated,
		IsActive:        r.IsActive,
		IsAnonymous:     r.IsAnonymous,
		IsSuperuser:     r.IsSuperuser,
		UpdateDate:      r.UpdateDate,
		DeltaSeconds:    delta,
	}
}

// AddMemberRequest holds the invite payload.
type AddMemberRequest struct {
	Role         string  `json:"role"`
	DepartmentID *string `json:"department_id"`
	Email        string  `json:"email"`
}

// AddMemberResponse holds the new member's public data.
type AddMemberResponse struct {
	ID       string `json:"id"`
	Avatar   string `json:"avatar"`
	Email    string `json:"email"`
	Nickname string `json:"nickname"`
}

// AddMember invites a user (by email) to the tenant.
func (s *TenantService) AddMember(ctx context.Context, tenantID string, req *AddMemberRequest) (*AddMemberResponse, common.ErrorCode, error) {
	userID := permission.UserIDFromContext(ctx)
	if _, _, err := tenantMemberPermission(ctx, dao.DB.WithContext(ctx), tenantID, entity.TenantPermissionManageMembers); err != nil {
		return nil, tenantRoleErrorCode(err), err
	}
	if req == nil {
		return nil, common.CodeArgumentError, fmt.Errorf("request is required")
	}
	role := strings.TrimSpace(req.Role)
	if role == "editor" {
		role = TenantRoleNormal
	}
	if role != "" {
		if _, _, err := resolveAssignableWorkspaceRole(dao.DB.WithContext(ctx), tenantID, role, false); err != nil {
			return nil, common.CodeBadRequest, errors.New("请选择有效的成员角色")
		}
	}
	// Seat quota: inviting one member consumes one seat.
	if billingService := billing.Get(); billingService != nil && billingService.Enabled() {
		if quotaErr := billingService.CheckResources(ctx, tenantID, billing.ResourceDelta{Members: 1}); quotaErr != nil {
			var insufficient *billing.InsufficientResourceError
			if errors.As(quotaErr, &insufficient) {
				return nil, common.CodeBillingSeatsInsufficient, quotaErr
			}
			return nil, common.CodeServerError, quotaErr
		}
	}
	if strings.TrimSpace(req.Email) == "" {
		return nil, common.CodeArgumentError, fmt.Errorf("email is required")
	}
	if code, err := s.checkTenantInviteEnabled(ctx, tenantID); err != nil {
		return nil, code, err
	}

	invitee, err := s.userDAO.GetByEmail(ctx, dao.DB, req.Email)
	if err != nil {
		if dao.IsNotFoundErr(err) {
			return nil, common.CodeDataError, fmt.Errorf("user not found")
		}
		return nil, common.CodeDataError, err
	}
	var membership entity.UserTenant
	err = dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if req.DepartmentID != nil || role != "" {
			tenant, err := dao.LockActiveWorkspace(ctx, tx, tenantID)
			if err != nil {
				return err
			}
			if !tenant.SharesResources() || (req.DepartmentID != nil && tenant.WorkspaceType != entity.WorkspaceEnterprise) {
				return permission.ErrResourceNotFound
			}
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantAdmin); err != nil {
				return err
			}
			var inviteBaseRole string
			if role != "" {
				var resolvedRole string
				resolvedRole, inviteBaseRole, err = resolveAssignableWorkspaceRole(tx, tenantID, role, false)
				if err != nil {
					return common.NewCodedError(common.CodeBadRequest, "请选择有效的成员角色")
				}
				role = resolvedRole
			}
			if inviteBaseRole == TenantRoleAdmin {
				if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
					return common.NewCodedError(common.CodeForbidden, "仅所有者可邀请管理员")
				}
			}
			if req.DepartmentID != nil {
				if err := loadWorkspaceDepartment(tx, tenantID, *req.DepartmentID); err != nil {
					return err
				}
			}
		}
		var existing entity.UserTenant
		loadErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND tenant_id = ?", invitee.ID, tenantID).Take(&existing).Error
		if loadErr != nil && !errors.Is(loadErr, gorm.ErrRecordNotFound) {
			return fmt.Errorf("load existing Tenant membership: %w", loadErr)
		}
		if errors.Is(loadErr, gorm.ErrRecordNotFound) {
			status := entity.TenantMembershipStatusInvited
			membership = entity.UserTenant{Role: role, WorkspaceDepartmentID: req.DepartmentID, ID: common.GenerateUUID(), UserID: invitee.ID, TenantID: tenantID, InvitedBy: userID, Status: &status}
			if err := tx.Create(&membership).Error; err != nil {
				return fmt.Errorf("failed to create invitation: %w", err)
			}
			return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.member.invited", "user", invitee.ID, "tenant_membership", membership.ID, "invite", 0, 0, nil,
				map[string]interface{}{"user_id": invitee.ID, "email": invitee.Email, "role": membership.Role, "invited_by": userID, "status": status})
		}
		oldStatus := tenantMembershipStatus(existing.Status)
		switch oldStatus {
		case entity.TenantMembershipStatusJoined:
			if existing.Role == TenantRoleOwner {
				return common.NewCodedError(common.CodeDataError, "user is already the tenant owner")
			}
			return common.NewCodedError(common.CodeDataError, "user is already a member")
		case entity.TenantMembershipStatusInvited:
			return common.NewCodedError(common.CodeDataError, "user already has a pending invitation")
		case entity.TenantMembershipStatusRequested, entity.TenantMembershipStatusRejected, entity.TenantMembershipStatusLeft, entity.TenantMembershipStatusRemoved:
		default:
			return common.NewCodedError(common.CodeConflict, "Tenant membership has an unsupported status")
		}
		before := map[string]interface{}{"user_id": invitee.ID, "role": existing.Role, "status": oldStatus, "invited_by": existing.InvitedBy}
		status := entity.TenantMembershipStatusInvited
		if err := tx.Model(&entity.UserTenant{}).Where("id = ?", existing.ID).Updates(map[string]interface{}{"role": role, "status": status, "invited_by": userID, "workspace_department_id": req.DepartmentID, "joined_at": nil}).Error; err != nil {
			return fmt.Errorf("reinvite Tenant member: %w", err)
		}
		existing.Role, existing.InvitedBy, existing.Status = role, userID, &status
		membership = existing
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.member.invited", "user", invitee.ID, "tenant_membership", membership.ID, "invite", 0, 0, before,
			map[string]interface{}{"user_id": invitee.ID, "email": invitee.Email, "role": membership.Role, "invited_by": userID, "status": status})
	})
	if err != nil {
		return nil, tenantRoleErrorCode(err), err
	}

	return tenantMemberResponse(invitee), common.CodeSuccess, nil
}

// RemoveMember removes a user from the tenant. The owner may remove members,
// and a member may remove themselves. An invitee may decline their own pending
// invitation. The tenant owner cannot be removed.
func (s *TenantService) RemoveMember(ctx context.Context, tenantID, targetUserID, recipientID string) (common.ErrorCode, error) {
	userID := permission.UserIDFromContext(ctx)
	if s.userTenantDAO == nil {
		return common.CodeServerError, fmt.Errorf("userTenantDAO not initialized")
	}
	self := userID == targetUserID
	if !self {
		if _, _, err := tenantMemberPermission(ctx, dao.DB.WithContext(ctx), tenantID, entity.TenantPermissionManageMembers); err != nil {
			return tenantRoleErrorCode(err), err
		}
	}
	shared, err := isSharedWorkspace(ctx, tenantID)
	if err != nil {
		return tenantRoleErrorCode(err), err
	}
	if recipientID != "" && !shared {
		return common.CodeBadRequest, errors.New("只能在当前空间内转交个人知识库。")
	}
	err = dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if shared {
			if _, err := dao.LockActiveWorkspace(ctx, tx, tenantID); err != nil {
				return err
			}
		}
		var membership entity.UserTenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND tenant_id = ?", targetUserID, tenantID).Take(&membership).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewCodedError(common.CodeDataError, "user has no Tenant membership or invitation")
			}
			return fmt.Errorf("load Tenant membership: %w", err)
		}
		oldStatus := tenantMembershipStatus(membership.Status)
		if oldStatus == entity.TenantMembershipStatusRemoved || oldStatus == entity.TenantMembershipStatusRejected || oldStatus == entity.TenantMembershipStatusLeft {
			return nil
		}
		targetBaseRole, err := resolveEffectiveBaseRole(tx, tenantID, membership.Role)
		if err != nil {
			return err
		}
		if targetBaseRole == TenantRoleOwner {
			return common.NewCodedError(common.CodeArgumentError, "cannot remove or leave the tenant owner")
		}
		if targetBaseRole == TenantRoleAdmin && targetUserID != userID {
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantOwner); err != nil {
				return err
			}
		}

		var transferred int64
		if shared && !self {
			if err := permission.NewLockingDatabaseChecker(tx).CheckTenant(ctx, tenantID, permission.TenantAdmin); err != nil {
				return err
			}
			if oldStatus == entity.TenantMembershipStatusJoined {
				if recipientID != "" {
					var err error
					transferred, err = transferPrivateDatasets(ctx, tx, tenantID, targetUserID, recipientID)
					if err != nil {
						return err
					}
				} else {
					var count int64
					if err := privateWorkspaceDatasets(tx, tenantID, targetUserID).Count(&count).Error; err != nil {
						return err
					}
					if count > 0 {
						return common.NewCodedError(common.CodeConflict, "该成员仍有个人知识库，请指定空间内的资产接收人后再移出。")
					}
				}
			}
		}
		newStatus := entity.TenantMembershipStatusRemoved
		eventType, actionType := "tenant.member.removed", "remove"
		if self {
			switch oldStatus {
			case entity.TenantMembershipStatusInvited:
				if recipientID != "" {
					return common.NewCodedError(common.CodeBadRequest, "只有正式成员可以转交个人知识库。")
				}
				newStatus = entity.TenantMembershipStatusRejected
				eventType, actionType = "tenant.invitation.declined", "reject"
			case entity.TenantMembershipStatusJoined:
				if shared {
					var err error
					transferred, err = transferPrivateDatasets(ctx, tx, tenantID, userID, recipientID)
					if err != nil {
						return err
					}
				}
				newStatus = entity.TenantMembershipStatusLeft
				eventType, actionType = "tenant.member.left", "leave"
			default:
				return common.NewCodedError(common.CodeDataError, "user has no active Tenant membership or invitation")
			}
		} else if oldStatus == entity.TenantMembershipStatusInvited {
			eventType, actionType = "tenant.invitation.revoked", "revoke"
		}

		before := map[string]interface{}{
			"user_id": membership.UserID, "role": membership.Role,
			"invited_by": membership.InvitedBy, "status": oldStatus,
		}
		if err := tx.Model(&entity.UserTenant{}).Where("id = ?", membership.ID).
			Updates(map[string]interface{}{"role": "", "status": newStatus, "workspace_department_id": nil}).Error; err != nil {
			return fmt.Errorf("update Tenant membership status: %w", err)
		}
		if tx.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
			if err := tx.Where("tenant_id = ? AND user_id = ?", tenantID, targetUserID).
				Delete(&entity.WorkspaceDepartmentMember{}).Error; err != nil {
				return fmt.Errorf("clear department memberships: %w", err)
			}
		}
		var revokedGrants int64
		if tx.Migrator().HasTable(&entity.ResourceGrant{}) {
			res := tx.Where("tenant_id = ? AND subject_type = ? AND subject_id = ?",
				tenantID, entity.GrantSubjectUser, targetUserID).
				Delete(&entity.ResourceGrant{})
			if res.Error != nil {
				return fmt.Errorf("clear member resource grants: %w", res.Error)
			}
			revokedGrants = res.RowsAffected
		}
		after := map[string]interface{}{
			"user_id": membership.UserID, "role": "",
			"invited_by": membership.InvitedBy, "status": newStatus,
		}
		if transferred > 0 {
			after["dataset_recipient_user_id"] = recipientID
			after["transferred_dataset_count"] = transferred
		}
		if revokedGrants > 0 {
			after["revoked_grant_count"] = revokedGrants
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, eventType, "user", targetUserID, "tenant_membership", membership.ID, actionType, 0, 0, before, after)
	})
	if err != nil {
		return tenantRoleErrorCode(err), err
	}
	return common.CodeSuccess, nil
}

// AcceptInvite activates the invited role or the tenant default.
func (s *TenantService) AcceptInvite(ctx context.Context, tenantID string) (common.ErrorCode, error) {
	userID := permission.UserIDFromContext(ctx)
	// Seat quota is enforced again at acceptance time: several pending
	// invitations can each fit the remaining seat but not all of them.
	if billingService := billing.Get(); billingService != nil && billingService.Enabled() {
		if quotaErr := billingService.CheckResources(ctx, tenantID, billing.ResourceDelta{Members: 1}); quotaErr != nil {
			if _, ok := quotaErr.(*billing.InsufficientResourceError); ok {
				return common.CodeBillingSeatsInsufficient, quotaErr
			}
			return common.CodeServerError, quotaErr
		}
	}

	if s.userTenantDAO == nil {
		return common.CodeServerError, fmt.Errorf("userTenantDAO not initialized")
	}
	err := dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var membership entity.UserTenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND tenant_id = ?", userID, tenantID).Take(&membership).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewCodedError(common.CodeDataError, "no pending invitation found")
			}
			return fmt.Errorf("load pending Tenant invitation: %w", err)
		}
		if tenantMembershipStatus(membership.Status) != entity.TenantMembershipStatusInvited {
			return common.NewCodedError(common.CodeArgumentError, "no pending invitation to accept")
		}
		role, err := resolveTenantInviteRole(tx, tenantID)
		if err != nil {
			return err
		}
		if membership.Role == TenantRoleViewer || membership.Role == TenantRoleAdmin || membership.Role == TenantRoleNormal {
			role = tenantInviteRole{value: membership.Role}
		}
		if strings.TrimSpace(role.value) == "" {
			return common.NewCodedError(common.CodeConflict, "Tenant default role is invalid")
		}
		status := entity.TenantMembershipStatusJoined
		if err := tx.Model(&entity.UserTenant{}).Where("id = ?", membership.ID).
			Updates(map[string]interface{}{"role": role.value, "status": status, "joined_at": time.Now().UnixMilli()}).Error; err != nil {
			return fmt.Errorf("accept Tenant invitation: %w", err)
		}
		if membership.WorkspaceDepartmentID != nil && *membership.WorkspaceDepartmentID != "" && tx.Migrator().HasTable(&entity.WorkspaceDepartmentMember{}) {
			link := entity.WorkspaceDepartmentMember{
				ID:           common.GenerateToken(),
				TenantID:     tenantID,
				DepartmentID: *membership.WorkspaceDepartmentID,
				UserID:       userID,
				IsPrimary:    true,
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error; err != nil {
				return fmt.Errorf("link invited department membership: %w", err)
			}
		}
		before := map[string]interface{}{"user_id": userID, "role": membership.Role, "status": tenantMembershipStatus(membership.Status)}
		after := map[string]interface{}{"user_id": userID, "role": role.value, "status": status}
		if role.roleID != nil {
			after["role_id"] = *role.roleID
		}
		if role.roleName != "" {
			after["role_name"] = role.roleName
		}
		return recordTenantPermissionChange(ctx, tx, tenantID, "tenant.member.joined", "user", userID, "tenant_membership", membership.ID, "join", 0, 0, before, after)
	})
	if err != nil {
		return tenantRoleErrorCode(err), err
	}
	return common.CodeSuccess, nil
}

func tenantMembershipStatus(status *string) string {
	if status == nil {
		return ""
	}
	return *status
}

func tenantMemberResponse(user *entity.User) *AddMemberResponse {
	avatar := ""
	if user.Avatar != nil {
		avatar = *user.Avatar
	}
	return &AddMemberResponse{ID: user.ID, Avatar: avatar, Email: user.Email, Nickname: user.Nickname}
}
