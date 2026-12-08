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
	Name string `json:"name" binding:"required"`
}

// CreateWorkspace creates an enterprise workspace for the authenticated user.
func (h *TenantHandler) CreateWorkspace(c *gin.Context) {
	var req workspaceNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "workspace name is required")
		return
	}
	workspace, err := h.tenantService.CreateWorkspace(c.Request.Context(), req.Name)
	respondWorkspace(c, workspace, err)
}

// RenameWorkspace updates an enterprise workspace name.
func (h *TenantHandler) RenameWorkspace(c *gin.Context) {
	var req workspaceNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "workspace name is required")
		return
	}
	respondWorkspace(c, nil, h.tenantService.RenameWorkspace(c.Request.Context(), c.Param("tenant_id"), req.Name))
}

// ArchiveWorkspace archives an enterprise workspace.
func (h *TenantHandler) ArchiveWorkspace(c *gin.Context) {
	respondWorkspace(c, nil, h.tenantService.ArchiveWorkspace(c.Request.Context(), c.Param("tenant_id")))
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
