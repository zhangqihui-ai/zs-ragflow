package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/server/config"
	"ragflow/internal/service"
)

func TestMCPPublishedEndpoints(t *testing.T) {
	recorder := httptest.NewRecorder()
	router := gin.New()
	router.GET("/api/v1/mcp/published", (&MCPServerHandler{}).ListPublishedEndpoints)
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/mcp/published", nil))

	var response struct {
		Code int `json:"code"`
		Data []struct {
			Path  string `json:"path"`
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != 0 || len(response.Data) != 2 {
		t.Fatalf("unexpected endpoint response: %s", recorder.Body.String())
	}
	general, chat := response.Data[0], response.Data[1]
	if general.Path != "/api/v1/mcp" || len(general.Tools) != 4 ||
		chat.Path != "/api/v1/mcp/chat" || len(chat.Tools) != 2 ||
		chat.Tools[0].Name != "zs-rag_list_chats" || chat.Tools[1].Name != "zs-rag_ask" {
		t.Fatalf("unexpected endpoint catalog: %+v", response.Data)
	}
}

func TestStandaloneMCPIdentityAndRevocation(t *testing.T) {
	for _, mode := range []string{"self-host", "host"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			revoked := false
			lastKey := ""
			auth := &AuthHandler{userService: &stubUserTokenResolver{resolveAccessTokenFn: func(ctx context.Context, key string) (*service.AuthIdentity, common.ErrorCode, error) {
				calls++
				lastKey = key
				if mode == "self-host" && calls == 1 {
					if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 60*time.Second {
						t.Error("missing bounded key preflight")
					}
				}
				if revoked {
					return nil, common.CodeUnauthorized, errors.New("revoked")
				}
				return &service.AuthIdentity{User: &entity.User{ID: key}}, common.CodeSuccess, nil
			}}}
			h, err := (&MCPServerHandler{}).NewStandalone(t.Context(), auth, config.MCPConfig{LaunchMode: mode, HostAPIKey: "configured-key", SSE: true, StreamableHTTP: true, JSONResponse: true})
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			warmup := 0
			if mode == "self-host" {
				warmup = 1
			}
			if calls != warmup {
				t.Fatalf("startup auth calls=%d want %d", calls, warmup)
			}
			for _, key := range []string{"alice", "bob"} {
				req := httptest.NewRequest(http.MethodGet, "http://localhost/unknown", nil)
				req.Header.Set("Authorization", "Bearer "+key)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				want := key
				if mode == "self-host" {
					want = "configured-key"
				}
				if w.Code != http.StatusNotFound || lastKey != want {
					t.Fatalf("credential mapping: %d %q", w.Code, lastKey)
				}
			}
			if calls != warmup+2 {
				t.Fatalf("identity cached: %d calls", calls)
			}
			revoked = true
			req := httptest.NewRequest(http.MethodGet, "http://localhost/mcp", nil)
			req.Header.Set("Authorization", "Bearer alice")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("revoked key accepted: %d", w.Code)
			}
		})
	}
}

func TestStandaloneMCPRejectsInvalidConfiguredKey(t *testing.T) {
	auth := &AuthHandler{userService: &stubUserTokenResolver{}}
	h, err := (&MCPServerHandler{}).NewStandalone(t.Context(), auth, config.MCPConfig{LaunchMode: "self-host", HostAPIKey: "do-not-print-me"})
	if h != nil || err == nil || err.Error() != "invalid configured MCP API key" {
		t.Fatalf("invalid preflight result: handler=%v error=%v", h, err)
	}
}
