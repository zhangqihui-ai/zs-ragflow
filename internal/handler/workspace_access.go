package handler

import (
	"net/http"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/service"

	"github.com/gin-gonic/gin"
)

// WorkspaceAccess checks the current membership resolved on each authenticated request.
// Tenant routes apply their own checks against the target space, which can differ
// from the active one (switching, accepting invitations, leaving a space).
func WorkspaceAccess(c *gin.Context) {
	if !allowsWorkspaceRequest(c.GetString("workspace_role"), c.Request.Method, c.FullPath()) {
		common.Respond(c, http.StatusForbidden, common.CodeForbidden, nil, "当前空间角色无权执行此操作")
		c.Abort()
		return
	}
	c.Next()
}

func allowsWorkspaceRequest(role, method, route string) bool {
	if strings.HasPrefix(route, "/api/v1/platform/") {
		return true
	}
	if role != service.TenantRoleViewer && role != service.TenantRoleNormal {
		return true
	}
	path := strings.TrimPrefix(route, "/api/v1/")
	read := method == http.MethodGet || method == http.MethodHead
	if !read && (path == "users/me/models" || path == "providers" || strings.HasPrefix(path, "providers/") || path == "models" || strings.HasPrefix(path, "models/") || path == "mcp" || strings.HasPrefix(path, "mcp/servers")) {
		return false
	}
	if role != service.TenantRoleViewer {
		return true
	}
	if read {
		switch path {
		case "datasets/:dataset_id/documents/:document_id", "files/:id", "agents/download", "agents/attachments/:attachment_id/download", "system/keys", "system/tokens", "langfuse/api-key":
			return false
		}
		return !strings.HasSuffix(path, "/files/:file_id/content")
	}
	if path == "tenants" || strings.HasPrefix(path, "tenants/") || path == "users/me" {
		return true
	}
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "auth/logout", "users/me/workspace-teams/:tenant_id/switch",
		"chats/:chat_id/sessions", "chat/completions", "chat/recommendation", "chat/mindmap", "chat/audio/speech", "openai/:chat_id/chat/completions",
		"retrieval", "datasets/search", "datasets/:dataset_id/search", "searches/:search_id/completions", "searchbots/related-questions", "searchbots/retrieval", "searchbots/ask", "searchbots/mindmap",
		"agents/:canvas_id/sessions", "agents/:canvas_id/run", "agents/chat/completions", "tasks/:session_id/cancel", "chatbots/:dialog_id/completions", "agentbots/:agent_id/completions":
		return true
	}
	return false
}
