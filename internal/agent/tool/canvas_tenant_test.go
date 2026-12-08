package tool

import (
	"errors"
	"testing"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/permission"
	"ragflow/internal/service/nlp"
)

func TestCanvasTenantRequiresWorkspace(t *testing.T) {
	state := runtime.NewCanvasState("run", "session")
	state.Sys["user_id"] = "member"
	ctx := runtime.WithState(t.Context(), state)
	if got := canvasTenantID(ctx); got != "" {
		t.Fatalf("user identity became a workspace: %q", got)
	}
	adapter := &NLPRetrievalAdapter{svc: &nlp.RetrievalService{}}
	if _, err := adapter.Search(ctx, nil, RetrievalRequest{Query: "hello", DatasetIDs: []string{"kb"}}); !errors.Is(err, permission.ErrPermissionDenied) {
		t.Fatalf("missing workspace must fail before dataset lookup: %v", err)
	}
	ctx = permission.WithIdentity(ctx, "member", "enterprise")
	if got := canvasTenantID(ctx); got != "enterprise" {
		t.Fatalf("permission workspace = %q", got)
	}
	state.Sys["tenant_id"] = "other-enterprise"
	if _, err := adapter.Search(ctx, nil, RetrievalRequest{Query: "hello", DatasetIDs: []string{"kb"}}); !errors.Is(err, permission.ErrIdentityMismatch) {
		t.Fatalf("workspace mismatch must fail before dataset lookup: %v", err)
	}
}
