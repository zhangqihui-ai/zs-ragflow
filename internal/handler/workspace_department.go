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
	"encoding/json"

	"ragflow/internal/common"
	"ragflow/internal/permission"
	"ragflow/internal/service"

	"github.com/gin-gonic/gin"
)

func currentDepartmentWorkspace(c *gin.Context) (string, bool) {
	tenantID := c.Param("tenant_id")
	if permission.TenantIDFromContext(c.Request.Context()) != tenantID {
		respondPermissionError(c, permission.ErrPermissionDenied, false)
		return "", false
	}
	return tenantID, true
}

func (h *TenantHandler) ListWorkspaceDepartments(c *gin.Context) {
	if tenantID, ok := currentDepartmentWorkspace(c); ok {
		departments, err := h.tenantService.ListWorkspaceDepartments(c.Request.Context(), tenantID)
		respondWorkspace(c, departments, err)
	}
}

func (h *TenantHandler) CreateWorkspaceDepartment(c *gin.Context) {
	h.saveWorkspaceDepartment(c, "")
}

func (h *TenantHandler) RenameWorkspaceDepartment(c *gin.Context) {
	h.saveWorkspaceDepartment(c, c.Param("department_id"))
}

func (h *TenantHandler) saveWorkspaceDepartment(c *gin.Context, departmentID string) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok {
		return
	}
	var req service.DepartmentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "请输入部门名称")
		return
	}
	department, err := h.tenantService.SaveWorkspaceDepartment(c.Request.Context(), tenantID, departmentID, req)
	respondWorkspace(c, department, err)
}

func (h *TenantHandler) DeleteWorkspaceDepartment(c *gin.Context) {
	if tenantID, ok := currentDepartmentWorkspace(c); ok {
		respondWorkspace(c, nil, h.tenantService.DeleteWorkspaceDepartment(c.Request.Context(), tenantID, c.Param("department_id")))
	}
}

func (h *TenantHandler) AssignWorkspaceDepartment(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok {
		return
	}
	var req struct {
		DepartmentIDs []string        `json:"department_ids"`
		DepartmentID  json.RawMessage `json:"department_id"`
		UserIDs       []string        `json:"user_ids"`
		RemoveIDs     []string        `json:"remove_user_ids"`
	}
	var departmentID *string
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "请选择部门和成员")
		return
	}
	if req.DepartmentIDs != nil && req.DepartmentID == nil && len(req.RemoveIDs) == 0 {
		respondWorkspace(c, nil, h.tenantService.SetMemberDepartments(c.Request.Context(), tenantID, req.UserIDs, req.DepartmentIDs))
		return
	}
	if req.DepartmentIDs != nil || json.Unmarshal(req.DepartmentID, &departmentID) != nil {
		common.RespondError(c, common.CodeBadRequest, "请选择部门和成员")
		return
	}
	respondWorkspace(c, nil, h.tenantService.AssignWorkspaceDepartment(c.Request.Context(), tenantID, departmentID, req.UserIDs, req.RemoveIDs))
}
