package handler

import "testing"

func TestWorkspaceRoleRequests(t *testing.T) {
	for _, tc := range []struct {
		method, path   string
		viewer, editor bool
	}{
		{"POST", "documents/upload", false, true}, {"POST", "agents/:canvas_id/upload", false, true},
		{"POST", "datasets/:dataset_id/documents", false, true}, {"GET", "datasets/:dataset_id/documents/:document_id", false, true},
		{"GET", "documents/:id/preview", true, true}, {"POST", "chat/completions", true, true},
		{"POST", "chats/:chat_id/sessions", true, true}, {"PATCH", "chats/:chat_id", false, true},
		{"POST", "retrieval", true, true}, {"POST", "agents/:canvas_id/run", true, true},
		{"POST", "mcp/servers", false, false}, {"PATCH", "models/default", false, false},
		{"PUT", "providers", false, false}, {"DELETE", "files", false, true},
		{"POST", "users/me/workspace-teams/:tenant_id/switch", true, true},
	} {
		for role, want := range map[string]bool{"admin": true, "owner": true, "normal": tc.editor, "viewer": tc.viewer} {
			if got := allowsWorkspaceRequest(role, tc.method, "/api/v1/"+tc.path); got != want {
				t.Errorf("%s %s %s allowed=%t", role, tc.method, tc.path, got)
			}
		}
	}
}

func TestWorkspaceRouteFeatureMapping(t *testing.T) {
	cases := []struct {
		method, path string
		wantFeat     string
		wantAction   string
		wantOK       bool
	}{
		{"GET", "datasets", "dataset", "read", true},
		{"POST", "datasets", "dataset", "write", true},
		{"POST", "retrieval", "dataset", "read", true},
		{"POST", "datasets/:dataset_id/documents", "document", "write", true},
		{"GET", "datasets/:dataset_id/documents/:document_id", "document", "read", true},
		{"POST", "chat/completions", "chat", "read", true},
		{"PATCH", "chats/:chat_id", "chat", "write", true},
		{"POST", "agents/:canvas_id/run", "agent", "read", true},
		{"POST", "agents", "agent", "write", true},
		{"POST", "mcp/servers", "mcp", "write", true},
		{"GET", "tenants/:tenant_id/audit/permissions", "audit", "read", true},
		{"POST", "auth/logout", "", "", false},
	}
	for _, tc := range cases {
		feat, act, ok := workspaceRouteFeature(tc.method, "/api/v1/"+tc.path)
		if ok != tc.wantOK || string(feat) != tc.wantFeat || string(act) != tc.wantAction {
			t.Errorf("%s %s => (%q, %q, %t), want (%q, %q, %t)", tc.method, tc.path, feat, act, ok, tc.wantFeat, tc.wantAction, tc.wantOK)
		}
	}
}
