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

package handler

import (
	"errors"

	"ragflow/internal/common"

	"github.com/gin-gonic/gin"
)

type workspaceNameRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

// CreateWorkspace creates an enterprise workspace for the authenticated user.
func (h *TenantHandler) CreateWorkspace(c *gin.Context) {
	var req workspaceNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "workspace name is required")
		return
	}
	workspace, err := h.tenantService.CreateWorkspace(c.Request.Context(), req.Name, req.Description)
	respondWorkspace(c, workspace, err)
}

// UpdateWorkspace updates a workspace's editable metadata.
func (h *TenantHandler) UpdateWorkspace(c *gin.Context) {
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "空间信息格式不正确。")
		return
	}
	respondWorkspace(c, nil, h.tenantService.UpdateWorkspace(c.Request.Context(), c.Param("tenant_id"), req.Name, req.Description))
}

func (h *TenantHandler) SetWorkspaceStorageQuota(c *gin.Context) {
	var req struct {
		QuotaBytes int64 `json:"storage_quota_bytes" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "请输入有效的存储配额。")
		return
	}
	respondWorkspace(c, nil, h.tenantService.SetWorkspaceStorageQuota(c.Request.Context(), c.Param("tenant_id"), req.QuotaBytes))
}

// ArchiveWorkspace archives an enterprise workspace.
func (h *TenantHandler) ArchiveWorkspace(c *gin.Context) {
	respondWorkspace(c, nil, h.tenantService.ArchiveWorkspace(c.Request.Context(), c.Param("tenant_id")))
}

func (h *TenantHandler) GetWorkspaceLeaveDetails(c *gin.Context) {
	tenantID := c.Param("tenant_id")
	if targetUserID := c.Query("user_id"); targetUserID != "" {
		details, err := h.tenantService.WorkspaceMemberRemovalDetails(c.Request.Context(), tenantID, targetUserID)
		respondWorkspace(c, details, err)
		return
	}
	details, err := h.tenantService.WorkspaceLeaveDetails(c.Request.Context(), tenantID)
	respondWorkspace(c, details, err)
}

// SetWorkspaceMemberRole changes a member's role or transfers ownership.
func (h *TenantHandler) SetWorkspaceMemberRole(c *gin.Context) {
	var req struct {
		Role string `json:"role" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "workspace role is required")
		return
	}
	err := h.tenantService.SetWorkspaceMemberRole(c.Request.Context(), c.Param("tenant_id"), c.Param("user_id"), req.Role)
	respondWorkspace(c, nil, err)
}

func respondWorkspace(c *gin.Context, data interface{}, err error) {
	if err == nil {
		common.RespondSuccess(c, data, "success")
		return
	}
	var coded *common.CodedError
	if errors.As(err, &coded) {
		common.RespondError(c, coded.Code, coded.Error())
		return
	}
	respondPermissionError(c, err, false)
}
