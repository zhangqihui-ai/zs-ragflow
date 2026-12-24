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
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ragflow/internal/audit"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"github.com/gin-gonic/gin"
)

var safeAuditParamKeys = []string{
	"tenant_id", "dataset_id", "document_id", "department_id",
	"grant_id", "role_id", "user_id", "chat_id", "canvas_id",
	"resource_kind", "resource_id", "status", "role",
}

// RequestAuditMiddleware records mutating and sensitive read requests into
// ClickHouse request_audit_log asynchronously without blocking the caller.
func RequestAuditMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		client := audit.Default()
		if client == nil {
			c.Next()
			return
		}
		start := time.Now()
		c.Next()

		route := c.FullPath()
		method := c.Request.Method
		action, resourceKind, resourceID := classifyAuditAction(method, route, c)
		if action == "" {
			return
		}

		ctx := c.Request.Context()
		tenantID := permission.TenantIDFromContext(ctx)
		if tenantID == "" {
			tenantID = c.Param("tenant_id")
		}
		userID := permission.UserIDFromContext(ctx)
		var userEmail string
		if uVal, ok := c.Get("user"); ok {
			if u, ok := uVal.(*entity.User); ok && u != nil {
				userEmail = u.Email
			}
		}

		safeParams := make(map[string]string)
		for _, k := range safeAuditParamKeys {
			if v := c.Param(k); v != "" {
				safeParams[k] = v
			} else if v := c.Query(k); v != "" {
				safeParams[k] = v
			}
		}
		paramsBytes, _ := json.Marshal(safeParams)
		traceID := c.GetHeader("X-Request-Id")
		if traceID == "" {
			traceID = c.GetString("request_id")
		}

		client.EnqueueRequestEvent(audit.RequestAuditEvent{
			TenantID:       tenantID,
			UserID:         userID,
			UserEmail:      userEmail,
			Action:         action,
			Method:         method,
			Path:           route,
			ResourceKind:   resourceKind,
			ResourceID:     resourceID,
			SafeParamsJSON: string(paramsBytes),
			StatusCode:     uint16(c.Writer.Status()),
			LatencyMs:      uint32(time.Since(start).Milliseconds()),
			ClientIP:       c.ClientIP(),
			TraceID:        traceID,
		})
	}
}

func classifyAuditAction(method, route string, c *gin.Context) (action, resourceKind, resourceID string) {
	path := strings.TrimPrefix(route, "/api/v1/")
	switch {
	case method == http.MethodGet && path == "datasets/:dataset_id/documents/:document_id":
		return "document.download", "document", c.Param("document_id")
	case method == http.MethodPost && (path == "retrieval" || path == "datasets/search" || path == "datasets/:dataset_id/search"):
		return "dataset.retrieve", "dataset", c.Param("dataset_id")
	case method == http.MethodPost && (path == "chat/completions" || path == "chats/:chat_id/sessions"):
		return "chat.query", "chat", c.Param("chat_id")
	}
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		return "", "", ""
	}
	switch {
	case strings.HasPrefix(path, "tenants/:tenant_id/grants"):
		return "acl." + strings.ToLower(method), "resource_grant", c.Param("grant_id")
	case strings.HasPrefix(path, "tenants/:tenant_id/roles"):
		return "role." + strings.ToLower(method), "tenant_role", c.Param("role_id")
	case strings.HasPrefix(path, "tenants/:tenant_id/departments"):
		return "department." + strings.ToLower(method), "department", c.Param("department_id")
	case strings.HasPrefix(path, "tenants/:tenant_id/users"):
		return "member." + strings.ToLower(method), "tenant_membership", c.Param("user_id")
	case strings.HasPrefix(path, "tenants"):
		return "workspace." + strings.ToLower(method), "tenant", c.Param("tenant_id")
	case strings.HasPrefix(path, "datasets"):
		return "dataset." + strings.ToLower(method), "dataset", c.Param("dataset_id")
	case strings.HasPrefix(path, "documents"):
		return "document." + strings.ToLower(method), "document", c.Param("id")
	default:
		return "api." + strings.ToLower(method), "", ""
	}
}

func parseAuditFilter(c *gin.Context, tenantID string) audit.AuditFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	return audit.AuditFilter{
		TenantID:  tenantID,
		ActorID:   strings.TrimSpace(c.Query("actor_id")),
		Category:  strings.TrimSpace(c.Query("category")),
		EventType: strings.TrimSpace(c.Query("event_type")),
		Action:    strings.TrimSpace(c.Query("action")),
		Keyword:   strings.TrimSpace(c.Query("keywords")),
		StartTime: strings.TrimSpace(c.Query("start_time")),
		EndTime:   strings.TrimSpace(c.Query("end_time")),
		Page:      page,
		PageSize:  pageSize,
	}
}

func checkAuditReadAccess(c *gin.Context, tenantID string) bool {
	checker := permission.NewDatabaseChecker(dao.DB)
	if err := checker.CheckTenant(c.Request.Context(), tenantID, permission.TenantAdmin); err != nil {
		respondPermissionError(c, err, false)
		return false
	}
	if err := checker.CheckFeature(c.Request.Context(), "audit", permission.ActionRead); err != nil {
		respondPermissionError(c, err, false)
		return false
	}
	return true
}

func (h *TenantHandler) ListPermissionAuditLogs(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok || !checkAuditReadAccess(c, tenantID) {
		return
	}
	client := audit.Default()
	if client == nil {
		common.RespondSuccess(c, gin.H{"items": []audit.PermissionAuditEvent{}, "total": 0}, "success")
		return
	}
	items, total, err := client.QueryPermissionEvents(c.Request.Context(), parseAuditFilter(c, tenantID))
	if err != nil {
		common.RespondError(c, common.CodeServerError, fmt.Sprintf("查询权限审计日志失败: %v", err))
		return
	}
	common.RespondSuccess(c, gin.H{"items": items, "total": total}, "success")
}

func (h *TenantHandler) ListRequestAuditLogs(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok || !checkAuditReadAccess(c, tenantID) {
		return
	}
	client := audit.Default()
	if client == nil {
		common.RespondSuccess(c, gin.H{"items": []audit.RequestAuditEvent{}, "total": 0}, "success")
		return
	}
	items, total, err := client.QueryRequestEvents(c.Request.Context(), parseAuditFilter(c, tenantID))
	if err != nil {
		common.RespondError(c, common.CodeServerError, fmt.Sprintf("查询操作审计日志失败: %v", err))
		return
	}
	common.RespondSuccess(c, gin.H{"items": items, "total": total}, "success")
}

func (h *TenantHandler) ExportAuditLogs(c *gin.Context) {
	tenantID, ok := currentDepartmentWorkspace(c)
	if !ok || !checkAuditReadAccess(c, tenantID) {
		return
	}
	client := audit.Default()
	if client == nil {
		common.RespondError(c, common.CodeServerError, "ClickHouse 审计服务未启用")
		return
	}
	filter := parseAuditFilter(c, tenantID)
	filter.Page = 1
	filter.PageSize = 500

	auditType := c.DefaultQuery("type", "permissions")
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if auditType == "requests" {
		items, _, err := client.QueryRequestEvents(c.Request.Context(), filter)
		if err != nil {
			common.RespondError(c, common.CodeServerError, fmt.Sprintf("导出操作审计失败: %v", err))
			return
		}
		_ = w.Write([]string{"create_time", "user_email", "action", "method", "path", "resource_kind", "resource_id", "status_code", "latency_ms", "client_ip"})
		for _, it := range items {
			_ = w.Write([]string{
				it.CreateTime, it.UserEmail, it.Action, it.Method, it.Path,
				it.ResourceKind, it.ResourceID, strconv.Itoa(int(it.StatusCode)),
				strconv.Itoa(int(it.LatencyMs)), it.ClientIP,
			})
		}
	} else {
		items, _, err := client.QueryPermissionEvents(c.Request.Context(), filter)
		if err != nil {
			common.RespondError(c, common.CodeServerError, fmt.Sprintf("导出权限审计失败: %v", err))
			return
		}
		_ = w.Write([]string{"create_time", "actor_email", "category", "event_type", "action_type", "target_type", "target_id", "resource_kind", "resource_id", "before_permission", "after_permission"})
		for _, it := range items {
			_ = w.Write([]string{
				it.CreateTime, it.ActorEmail, it.Category, it.EventType, it.ActionType,
				it.TargetType, it.TargetID, it.ResourceKind, it.ResourceID,
				strconv.Itoa(int(it.BeforePermission)), strconv.Itoa(int(it.AfterPermission)),
			})
		}
	}
	w.Flush()
	filename := fmt.Sprintf("audit-%s-%s.csv", auditType, time.Now().Format("20060102-150405"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}
