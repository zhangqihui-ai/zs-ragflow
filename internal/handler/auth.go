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
	"context"
	"fmt"
	"net/http"
	"strings"

	"ragflow/internal/common"

	"ragflow/internal/permission"
	"ragflow/internal/server/local"
	"ragflow/internal/service"
	"ragflow/internal/service/billing"

	"github.com/gin-gonic/gin"
)

// billingAllowsAPIToken applies the paid-plan gate for API key holders across
// every authentication path. The plan belongs to the token's tenant, not to
// the user record it resolves to.
func billingAllowsAPIToken(ctx context.Context, tenantID string) bool {
	service := billing.Get()
	if service == nil || !service.Enabled() {
		return true
	}
	allowed, err := service.APIAuthAllowed(ctx, tenantID)
	return err == nil && allowed
}

// OpenAIKeyAuth authenticates the assistant catalog and name-based completion routes.
func (h *AuthHandler) OpenAIKeyAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		header := c.GetHeader("Authorization")
		fields := strings.Fields(header)
		if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
			service.WriteOpenAIError(c, http.StatusUnauthorized, "A Bearer API key is required.", "invalid_api_key")
			return
		}
		identity, code, err := h.userService.ResolveAPIToken(ctx, header)
		if err != nil || code != common.CodeSuccess || identity == nil || identity.User == nil {
			service.WriteOpenAIError(c, http.StatusUnauthorized, "Invalid API key.", "invalid_api_key")
			return
		}
		user := identity.User
		if (identity.APIToken != nil && identity.APIToken.DialogID != nil && *identity.APIToken.DialogID != "") ||
			(user.IsSuperuser != nil && *user.IsSuperuser) ||
			!billingAllowsAPIToken(ctx, identity.TenantID) {
			service.WriteOpenAIError(c, http.StatusForbidden, "API access is unavailable for this account.", "permission_denied")
			return
		}
		if !local.IsAdminAvailable() {
			service.WriteOpenAIError(c, http.StatusServiceUnavailable, "Authentication service is unavailable.", "service_unavailable")
			return
		}
		setAuthIdentity(c, identity)
		c.Set("email", user.Email)
		c.Set("auth_via_api_token", true)
		c.Next()
	}
}

// AuthHandler auth handler
type AuthHandler struct {
	userService userTokenResolver
}

// ResolveMCPUser applies the same API-key and user-token resolution used by
// the protected MCP routes, for the standalone native MCP transport.
func (h *AuthHandler) ResolveMCPUser(ctx context.Context, authorization string) (*service.AuthIdentity, error) {
	if authorization == "" {
		return nil, fmt.Errorf("missing authorization header")
	}
	if identity, code, err := h.userService.ResolveAccessToken(ctx, authorization); err == nil && code == common.CodeSuccess {
		return identity, nil
	}
	if identity, code, err := h.userService.ResolveAPIToken(ctx, authorization); err == nil && code == common.CodeSuccess {
		if !billingAllowsAPIToken(ctx, identity.TenantID) {
			return nil, fmt.Errorf("API key requires a Starter or Pro plan")
		}
		return identity, nil
	}
	return nil, fmt.Errorf("invalid authorization")
}

// userTokenResolver is the subset of UserService the auth
// middleware actually depends on. We keep it as a small interface
// so the test suite can swap in a stub without spinning up the
// full UserService (which requires a live Redis + token signing key).
type userTokenResolver interface {
	ResolveAccessToken(ctx context.Context, authorization string) (*service.AuthIdentity, common.ErrorCode, error)
	ResolveAPIToken(ctx context.Context, token string) (*service.AuthIdentity, common.ErrorCode, error)
	ResolveBetaAPIToken(ctx context.Context, token string) (*service.AuthIdentity, common.ErrorCode, error)
}

// NewAuthHandler create auth handler
func NewAuthHandler() *AuthHandler {
	return &AuthHandler{
		userService: service.NewUserService(),
	}
}

// BetaAuthMiddleware resolves a user token, API token, or beta API token
// from the Authorization header and sets the user on the gin.Context.
//
// A beta endpoint also accepts user and regular API tokens. Order of
// precedence:
//
//  1. User token             → ResolveAccessToken
//  2. API token              → ResolveAPIToken
//  3. Beta API token         → ResolveBetaAPIToken
//  4. Fall through           → code 102 "Authorization is not valid!"
//
// The user-token branch accepts either a raw token or a Bearer token.
func (h *AuthHandler) BetaAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		auth := c.GetHeader("Authorization")
		if auth == "" {
			if cookie, err := c.Cookie(oauthAuthCookie); err == nil {
				auth = cookie
			}
		}

		if auth == "" {
			// Mirror Python's login_required(auth_types=AUTH_BETA): any auth
			// failure on beta endpoints is a business error, not an HTTP 401.
			common.RespondError(c, common.CodeDataError, "Authorization is not valid!")
			c.Abort()
			return
		}
		if identity, code, err := h.userService.ResolveAccessToken(ctx, auth); err == nil && code == common.CodeSuccess {
			setAuthIdentity(c, identity)
			c.Next()
			return
		}
		// Then try a regular API token (non-beta public bot flow).
		if identity, code, err := h.userService.ResolveAPIToken(ctx, auth); err == nil && code == common.CodeSuccess {
			if !billingAllowsAPIToken(ctx, identity.TenantID) {
				common.RespondError(c, common.CodePermissionError, "API key requires a Starter or Pro plan")
				c.Abort()
				return
			}
			setAuthIdentity(c, identity)
			c.Set("auth_via_api_token", true)
			c.Next()
			return
		}
		// Fall back to beta API token (public bot access).
		if identity, code, err := h.userService.ResolveBetaAPIToken(ctx, auth); err == nil && code == common.CodeSuccess {
			if !billingAllowsAPIToken(ctx, identity.TenantID) {
				common.RespondError(c, common.CodePermissionError, "API key requires a Starter or Pro plan")
				c.Abort()
				return
			}
			setAuthIdentity(c, identity)
			c.Set("auth_via_beta_token", true)
			if identity.APIToken != nil && identity.APIToken.DialogID != nil {
				c.Set("agent_id", *identity.APIToken.DialogID)
			}
			c.Next()
			return
		}
		// Mirror Python's login_required(auth_types=AUTH_BETA).
		common.RespondError(c, common.CodeDataError, "Authorization is not valid!")
		c.Abort()
	}
}

// AuthMiddleware validates interactive sessions and enterprise credentials.
func (h *AuthHandler) AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		token := c.GetHeader("Authorization")
		if token == "" {
			common.Respond(c, http.StatusUnauthorized, 401, nil, "Missing Authorization header")
			c.Abort()
			return
		}

		authViaAPIToken := false

		identity, code, err := h.userService.ResolveAccessToken(ctx, token)
		if err != nil {
			identity, code, err = h.userService.ResolveAPIToken(ctx, token)
			if err != nil {
				common.Respond(c, http.StatusUnauthorized, code, nil, "Invalid access token")
				c.Abort()
				return
			}
			authViaAPIToken = true
		}

		// API keys are a paid capability: Trial tenants must upgrade first.
		if authViaAPIToken {
			if billingService := billing.Get(); billingService != nil && billingService.Enabled() {
				allowed, gateErr := billingService.APIAuthAllowed(ctx, identity.TenantID)
				if gateErr != nil {
					common.Respond(c, http.StatusForbidden, common.CodeForbidden, nil, gateErr.Error())
					c.Abort()
					return
				}
				if !allowed {
					common.Respond(c, http.StatusForbidden, common.CodeForbidden, nil, "API key requires a Starter or Pro plan")
					c.Abort()
					return
				}
			}
		}

		if authViaAPIToken && identity.User.IsSuperuser != nil && *identity.User.IsSuperuser {
			common.Respond(c, http.StatusForbidden, common.CodeForbidden, nil, "Super user shouldn't access the URL")
			c.Abort()
			return
		}

		if !local.IsAdminAvailable() {
			adminStatus := local.GetAdminStatus()
			errMsg := fmt.Sprintf("server error: %s", adminStatus.Reason)
			common.Warn(errMsg)
			common.Respond(c, http.StatusServiceUnavailable, common.CodeUnauthorized, nil, errMsg)
			c.Abort()
			return
		}

		if !authViaAPIToken && identity.User.IsSuperuser != nil && *identity.User.IsSuperuser {
			if !resolveManagement(c, identity) {
				return
			}
			if identity.TenantID != "" && !permission.HasManagementAccess(c.Request.Context(), identity.User.ID, identity.TenantID) {
				identity.WorkspaceTeamID = identity.TenantID
				identity.WorkspaceRole = permission.RoleOwner
				c.Request = c.Request.WithContext(permission.WithManagementAccess(c.Request.Context(), identity.User.ID, identity.TenantID))
			}
		}
		if identity.User.MustChangePassword && c.Request.URL.Path != "/api/v1/platform/password" && c.FullPath() != "/api/v1/users/me/workspace-teams" && c.FullPath() != "/api/v1/auth/logout" && !(c.FullPath() == "/api/v1/users/me" && c.Request.Method == "GET") {
			common.RespondError(c, common.CodeForbidden, "请先修改初始密码")
			c.Abort()
			return
		}
		expectedWorkspaceID := c.GetHeader("X-RAGFlow-Workspace")
		activeWorkspaceID := identity.TenantID
		path := strings.TrimPrefix(c.FullPath(), "/api/v1/")
		account := (path == "pipelines" && c.Request.Method == "GET" && c.Query("type") == "builtin") || path == "users/me" || path == "auth/logout" || strings.HasPrefix(path, "users/me/workspace-teams") || strings.HasPrefix(path, "platform/") || (path == "tenants" && c.Request.Method == "POST")
		if !account && activeWorkspaceID == "" {
			common.RespondError(c, common.CodeForbidden, "请先选择企业空间")
			c.Abort()
			return
		}
		if !account && expectedWorkspaceID != "" && expectedWorkspaceID != activeWorkspaceID {
			common.RespondError(c, common.CodeConflict, "企业空间已切换，请刷新页面")
			c.Abort()
			return
		}
		setAuthIdentity(c, identity)
		c.Set("email", identity.User.Email)
		c.Set("auth_via_api_token", authViaAPIToken)
		c.Next()
	}
}

func setAuthIdentity(c *gin.Context, identity *service.AuthIdentity) {
	c.Set("user", identity.User)
	c.Set("user_id", identity.User.ID)
	c.Set("tenant_id", identity.TenantID)
	c.Set("workspace_role", string(identity.WorkspaceRole))
	c.Set("workspace_custom_role_id", identity.WorkspaceCustomRoleID)
	ctx := permission.WithIdentity(c.Request.Context(), identity.User.ID, identity.TenantID)
	if identity.WorkspaceTeamID != "" {
		ctx = permission.WithWorkspaceTeam(ctx, identity.WorkspaceTeamID)
	}
	c.Request = c.Request.WithContext(ctx)
}
