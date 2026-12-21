package audit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestClickHouseAuditWriteAndQuery(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	var inserted []PermissionAuditEvent

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		queries = append(queries, q)
		switch {
		case strings.HasPrefix(q, "INSERT INTO permission_audit_log"):
			var ev PermissionAuditEvent
			if err := json.Unmarshal(body, &ev); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			inserted = append(inserted, ev)
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(q, "SELECT") && strings.Contains(q, "permission_audit_log"):
			resp := chJSONResponse[PermissionAuditEvent]{
				Data:                   inserted,
				RowsBeforeLimitAtLeast: uint64(len(inserted)),
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "ragflow", "secret", "ragflow")
	if err := client.EnsureSchema(t.Context()); err != nil {
		t.Fatalf("EnsureSchema failed: %v", err)
	}
	if err := client.WritePermissionEvent(t.Context(), PermissionAuditEvent{
		TenantID:        "team-1",
		EventType:       "resource.grant.updated",
		Category:        "resource_grant",
		ActorUserID:     "u-owner",
		ActorEmail:      "owner@test.local",
		ResourceKind:    "dataset",
		ResourceID:      "kb-1",
		ActionType:      "grant",
		AfterPermission: 2,
	}); err != nil {
		t.Fatalf("WritePermissionEvent failed: %v", err)
	}

	events, total, err := client.QueryPermissionEvents(t.Context(), AuditFilter{TenantID: "team-1", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("QueryPermissionEvents failed: %v", err)
	}
	if total != 1 || len(events) != 1 || events[0].EventType != "resource.grant.updated" {
		t.Fatalf("unexpected queried events: total=%d events=%+v", total, events)
	}
}
