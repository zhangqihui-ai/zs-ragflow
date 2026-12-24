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
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/mcp"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"
	"ragflow/internal/server/config"
	"ragflow/internal/service"
	dataset "ragflow/internal/service/dataset"
)

// MCPServerHandler handles MCP protocol requests (JSON-RPC over HTTP).
// It exposes RAGFlow capabilities as MCP tools to external AI clients.
type MCPServerHandler struct {
	chats            *service.ChatService
	sessions         *service.ChatSessionService
	listDatasetsFunc func(ctx context.Context, page, pageSize int, orderby string, desc bool) ([]map[string]interface{}, int64, error)
	listChatsFunc    func(ctx context.Context, page, pageSize int, orderby string, desc bool) ([]map[string]interface{}, int64, error)
	retrievalFunc    func(ctx context.Context, req mcp.RetrievalRequest) (string, error)
	askFunc          func(ctx context.Context, req mcp.AskRequest) (json.RawMessage, error)
}

// NewMCPServerHandler shares the service callbacks between API and standalone transports.
func NewMCPServerHandler(ds *dataset.DatasetService, chats *service.ChatService, sessions *service.ChatSessionService) *MCPServerHandler {
	return &MCPServerHandler{
		chats:    chats,
		sessions: sessions,
		listDatasetsFunc: func(ctx context.Context, page, pageSize int, orderby string, desc bool) ([]map[string]interface{}, int64, error) {
			return mcpListDatasets(ctx, ds, page, pageSize, orderby, desc)
		},
		listChatsFunc: func(ctx context.Context, page, pageSize int, orderby string, desc bool) ([]map[string]interface{}, int64, error) {
			return mcpListChats(ctx, chats, page, pageSize, orderby, desc)
		},
		retrievalFunc: func(ctx context.Context, req mcp.RetrievalRequest) (string, error) {
			return mcpRetrieval(ctx, ds, req)
		},
		askFunc: func(ctx context.Context, req mcp.AskRequest) (json.RawMessage, error) {
			result, err := sessions.Ask(ctx, req.ChatID, req.SessionID, req.Question)
			if err != nil {
				return nil, err
			}
			return json.Marshal(result)
		},
	}
}

func (h *MCPServerHandler) newTransport(resolveUser func(context.Context, string) (context.Context, error), opts mcp.Options) *mcp.Handler {
	return mcp.NewHandler(resolveUser, func() mcp.Connector {
		return mcp.NewServiceConnector(h.listDatasetsFunc, h.listChatsFunc, h.retrievalFunc, h.askFunc)
	}, opts)
}

// NewStandalone validates the configured identity before creating transport sessions.
// Self-host mode intentionally gives trusted clients the configured user's identity;
// host mode resolves each request's credentials independently.
func (h *MCPServerHandler) NewStandalone(ctx context.Context, auth *AuthHandler, cfg config.MCPConfig) (*mcp.Handler, error) {
	resolveUser := func(ctx context.Context, authorization string) (context.Context, error) {
		if cfg.LaunchMode == "self-host" {
			authorization = cfg.HostAPIKey
		}
		identity, err := auth.ResolveMCPUser(ctx, authorization)
		if err != nil || identity == nil || identity.User == nil || identity.User.MustChangePassword || identity.TenantID == "" {
			return nil, permission.ErrUnauthenticated
		}
		return permission.WithWorkspaceTeam(permission.WithIdentity(ctx, identity.User.ID, identity.TenantID), identity.TenantID), nil
	}
	if cfg.LaunchMode == "self-host" {
		authCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		_, err := resolveUser(authCtx, "")
		cancel()
		if err != nil {
			return nil, errors.New("invalid configured MCP API key")
		}
	}
	return h.newTransport(resolveUser, mcp.Options{SSE: cfg.SSE, StreamableHTTP: cfg.StreamableHTTP, JSONResponse: cfg.JSONResponse}), nil
}

// HandleMCP is the Gin handler for the MCP endpoint. It reads the JSON-RPC
// request body, creates a connector for the authenticated user, and returns
// the JSON-RPC response. The endpoint is placed behind AuthMiddleware
// so the user is already resolved from the Authorization header.
//
// @Summary MCP Endpoint (JSON-RPC over HTTP)
// @Tags mcp
// @Accept json
// @Produce json
// @Router /api/v1/mcp [post]
func (h *MCPServerHandler) HandleMCP(c *gin.Context) {
	h.handleAPI(c, mcp.Options{StreamableHTTP: true, JSONResponse: true})
}

// HandleQuestionAnsweringMCP exposes the assistant directory and question answering.
// @Summary Question answering MCP endpoint (JSON-RPC over HTTP)
// @Tags mcp
// @Accept json
// @Produce json
// @Router /api/v1/mcp/chat [post]
func (h *MCPServerHandler) HandleQuestionAnsweringMCP(c *gin.Context) {
	h.handleAPI(c, mcp.Options{StreamableHTTP: true, JSONResponse: true, QuestionAnsweringOnly: true})
}

// PublishedMCPKeyAuth accepts a workspace API key for a single-assistant MCP endpoint.
func (h *AuthHandler) PublishedMCPKeyAuth(c *gin.Context) {
	header := c.GetHeader("Authorization")
	fields := strings.Fields(header)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	identity, code, err := h.userService.ResolveAPIToken(c.Request.Context(), header)
	if err != nil || code != common.CodeSuccess || identity == nil || identity.User == nil || identity.APIToken == nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if (identity.APIToken.DialogID != nil && *identity.APIToken.DialogID != "") ||
		!billingAllowsAPIToken(c.Request.Context(), identity.TenantID) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	setAuthIdentity(c, identity)
	c.Request.Header.Set("Authorization", "Bearer "+fields[1])
	c.Next()
}

// HandlePublishedChatMCP serves only the assistant identified by the route.
func (h *MCPServerHandler) HandlePublishedChatMCP(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	chatID := c.Param("chat_id")
	publication, err := h.chats.ResolvePublishedChatMCP(ctx, chatID, mcp.Credential(c.Request.Header))
	if err != nil {
		common.Respond(c, http.StatusNotFound, common.CodeNotFound, nil, "Published assistant not found")
		return
	}
	h.handleAPI(c, mcp.Options{
		StreamableHTTP: true,
		JSONResponse:   true,
		PublishedAssistant: &mcp.PublishedAssistant{
			Name:        publication.Name,
			Description: publication.Description,
			Ask: func(ctx context.Context, req mcp.PublishedAskRequest) (json.RawMessage, error) {
				result, err := h.sessions.AskPublished(ctx, chatID, req.SessionID, req.Question, publication.SessionScope)
				if err != nil {
					return nil, err
				}
				return json.Marshal(result)
			},
		},
	})
}

// ChatMCPPublication reads or changes the publication for a managed assistant.
func (h *MCPServerHandler) ChatMCPPublication(c *gin.Context) {
	ctx, chatID := c.Request.Context(), c.Param("chat_id")
	var published bool
	var err error
	if c.Request.Method == http.MethodGet {
		published, err = h.chats.ChatMCPPublication(ctx, chatID)
	} else {
		published, err = h.chats.SetChatMCPPublication(ctx, chatID, c.Request.Method == http.MethodPut)
	}
	if err != nil {
		code, normalizedErr := permissionresponse.NormalizeHidden(err)
		common.RespondError(c, code, normalizedErr.Error())
		return
	}
	common.RespondSuccess(c, gin.H{"published": published}, "success")
}

// ListPublishedEndpoints describes the MCP endpoints available to API clients.
func (h *MCPServerHandler) ListPublishedEndpoints(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	assistants, err := h.chats.ListPublishedChatAssistants(c.Request.Context())
	if err != nil {
		code, normalizedErr := permissionresponse.Normalize(err)
		common.RespondError(c, code, normalizedErr.Error())
		return
	}
	endpoints := []gin.H{
		{"name": "zs-rag", "path": "/api/v1/mcp", "tools": mcp.PublishedTools(false)},
		{"name": "zs-rag-chat", "path": "/api/v1/mcp/chat", "tools": mcp.PublishedTools(true)},
	}
	for _, assistant := range assistants {
		endpoints = append(endpoints, gin.H{
			"name":  "zs-rag-chat-" + assistant.ID,
			"label": strings.TrimSpace(assistant.Name),
			"path":  "/api/v1/mcp/chat/" + url.PathEscape(assistant.ID),
			"tools": []any{mcp.PublishedAssistantTool(assistant.Name, assistant.Description)},
		})
	}
	common.RespondSuccess(c, endpoints, "success")
}

func (h *MCPServerHandler) handleAPI(c *gin.Context, opts mcp.Options) {
	hdl := h.newTransport(func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }, opts)
	defer hdl.Close()
	request := c.Request.Clone(c.Request.Context())
	request.URL.Path = "/mcp"
	// Preserve the legacy REST contract: callers historically sent ordinary
	// JSON without Streamable HTTP's dual Accept header.
	if accept := request.Header.Get("Accept"); accept == "" || accept == "application/json" {
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	hdl.ServeHTTP(c.Writer, request)
}

// mcpListDatasets wraps DatasetService.ListDatasets for the MCP tool handler,
// filling in default values for parameters that the MCP tool does not expose.
func mcpListDatasets(ctx context.Context, ds *dataset.DatasetService, page, pageSize int, orderby string, desc bool) ([]map[string]interface{}, int64, error) {
	if permission.UserIDFromContext(ctx) == "" {
		return nil, 0, permission.ErrUnauthenticated
	}
	data, total, _, err := ds.ListDatasets(ctx,
		"", "", page, pageSize, []dao.OrderTerm{{Column: orderby, Desc: desc}},
		"", nil, "", nil, "",
	)
	return data, total, err
}

// mcpListChats wraps ChatService.ListChats for the MCP tool handler,
// converting the typed response into a generic []map[string]interface{}.
func mcpListChats(ctx context.Context, chatService *service.ChatService, page, pageSize int, orderby string, desc bool) ([]map[string]interface{}, int64, error) {
	if permission.UserIDFromContext(ctx) == "" {
		return nil, 0, permission.ErrUnauthenticated
	}
	resp, err := chatService.ListChats(ctx, "1", "", "", "", page, pageSize, []dao.OrderTerm{{Column: orderby, Desc: desc}}, nil)
	if err != nil {
		return nil, 0, err
	}
	var chatList []map[string]interface{}
	for _, chat := range resp.Chats {
		chatList = append(chatList, map[string]interface{}{
			"id":          chat.ID,
			"name":        chat.Name,
			"description": chat.Description,
		})
	}
	return chatList, resp.Total, nil
}
