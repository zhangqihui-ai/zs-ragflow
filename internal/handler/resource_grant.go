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
	"ragflow/internal/common"
	"ragflow/internal/service"

	"github.com/gin-gonic/gin"
)

func (h *TenantHandler) ListResourceGrants(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok {
		return
	}
	items, err := h.tenantService.ListResourceGrants(c.Request.Context(), tenantID, c.Query("resource_kind"), c.Query("resource_id"))
	respondWorkspace(c, items, err)
}

func (h *TenantHandler) UpsertResourceGrants(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok {
		return
	}
	var req service.UpsertResourceGrantsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "授权参数格式不正确")
		return
	}
	respondWorkspace(c, nil, h.tenantService.UpsertResourceGrants(c.Request.Context(), tenantID, req))
}

func (h *TenantHandler) DeleteResourceGrant(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok {
		return
	}
	respondWorkspace(c, nil, h.tenantService.DeleteResourceGrant(c.Request.Context(), tenantID, c.Param("grant_id")))
}

func (h *TenantHandler) TransferResourceOwner(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok {
		return
	}
	var req service.TransferResourceOwnerInput
	if err := c.ShouldBindJSON(&req); err != nil {
		common.RespondError(c, common.CodeBadRequest, "所有权转交参数不正确")
		return
	}
	respondWorkspace(c, nil, h.tenantService.TransferResourceOwner(c.Request.Context(), tenantID, req))
}
