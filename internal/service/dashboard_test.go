package service

import (
	"context"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"ragflow/internal/entity"
	"testing"
	"time"
)

func TestDashboardTenantScopeAndUsage(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.EmbeddingUsage{}, &entity.APIReplyUsage{}); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE knowledgebase(created_by TEXT,permission TEXT,id TEXT, name TEXT, tenant_id TEXT, status TEXT)`,
		`CREATE TABLE document(id TEXT, kb_id TEXT, suffix TEXT, type TEXT, size INTEGER, status TEXT)`,
		`CREATE TABLE dialog(user_id TEXT,permission TEXT,id TEXT, name TEXT, tenant_id TEXT, status TEXT)`,
		`CREATE TABLE conversation(id TEXT, dialog_id TEXT, create_time INTEGER)`,
		`CREATE TABLE conversation_message(conversation_id TEXT, role TEXT, created_at REAL, usage TEXT, reference TEXT, position INTEGER)`,
		`CREATE TABLE api_4_conversation(id TEXT, dialog_id TEXT, create_time INTEGER, source TEXT)`,
		`CREATE TABLE api_4_conversation_message(conversation_id TEXT, role TEXT, created_at REAL, usage TEXT, reference TEXT, position INTEGER)`,
		`INSERT INTO knowledgebase VALUES('creator','team','kb-own','Knowledge','tenant-a','1'),('creator','team','kb-other','Other','tenant-b','1'),('creator','team','kb-deleted','Deleted','tenant-a','0')`,
		`INSERT INTO document VALUES('d1','kb-own','pdf','pdf',1024,'1'),('d2','kb-other','docx','doc',5000,'1'),('d3','kb-own','pdf','pdf',4096,'0')`,
		`INSERT INTO dialog VALUES('creator','team','own','Assistant','tenant-a','1'),('creator','team','other','Other assistant','tenant-b','1')`,
		`INSERT INTO conversation VALUES('s1','own',1735722000000),('s2','other',1735722000000)`,
		`INSERT INTO conversation_message VALUES('s1','user',1735722000,NULL,NULL,0),('s1','assistant',1735722000,'{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}','{"chunks":[{"kb_id":"kb-own"},{"kb_id":"kb-own"},{"kb_id":"kb-other"}]}',1),('s2','assistant',1735722000,'{"total_tokens":9999}',NULL,1)`,
		`INSERT INTO api_4_conversation VALUES('api-chat','own',1735722000000,'dialog'),('api-agent','own',1735722000000,'agent')`,
		`INSERT INTO api_4_conversation_message VALUES('api-chat','assistant',1735722000,'{"model":"test-model","input_tokens":4,"output_tokens":6,"total_tokens":10}',NULL,1),('api-agent','assistant',1735722000,'{"total_tokens":999}',NULL,1)`,
	}
	statements = append(statements, "ALTER TABLE conversation ADD COLUMN mcp_scope TEXT", "ALTER TABLE conversation_message ADD COLUMN metadata TEXT")
	for _, sql := range statements {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	result, err := loadDashboard(context.Background(), db, "tenant-a", "24h", now)
	if err != nil {
		t.Fatal(err)
	}
	if result.KnowledgeBases != 1 || result.Documents != 1 || result.StorageBytes != 1024 || result.Conversations != 2 || result.Messages != 3 {
		t.Fatalf("inventory or scope: %+v", result)
	}
	if result.TotalTokens != 35 || result.InputTokens != 24 || result.OutputTokens != 11 || result.PeriodTokens != 35 {
		t.Fatalf("usage: %+v", result)
	}
	if len(result.Recall) != 1 || result.Recall[0].Count != 1 || result.Recall[0].ID != "kb-own" {
		t.Fatalf("recalls should deduplicate chunks and exclude foreign KBs: %+v", result.Recall)
	}
	if len(result.Assistants) != 1 || result.Assistants[0].Count != 2 {
		t.Fatalf("assistant ranking: %+v", result.Assistants)
	}
	if len(result.Trend) != 24 || len(result.Daily) != 30 {
		t.Fatal("missing empty buckets")
	}
	var calls int64
	for _, p := range result.Trend {
		calls += p.Calls
		if p.Embedding != nil {
			t.Fatal("unknown embedding history must not be reported as zero")
		}
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
	for _, period := range []string{"7d", "30d"} {
		r, err := loadDashboard(context.Background(), db, "tenant-a", period, now)
		if err != nil || r.PeriodTokens != 35 {
			t.Fatalf("period %s: %+v %v", period, r, err)
		}
	}
	empty, err := loadDashboard(context.Background(), db, "empty", "7d", now)
	if err != nil || empty.TotalTokens != 0 || len(empty.Assistants) != 0 {
		t.Fatalf("empty tenant: %+v %v", empty, err)
	}
	if _, err = loadDashboard(context.Background(), db, "tenant-a", "invalid", now); err == nil {
		t.Fatal("invalid period accepted")
	}
	if result.Chats != 1 || len(result.ModelUsage) != 2 || result.ModelUsage[0].Model != "" || result.ModelUsage[1].Model != "test-model" || result.ModelUsage[1].Daily[20].Calls != 1 || result.Trend[20].Replies != (replyCounts{Web: 1, Share: 1}) || result.ModelUsage[1].Daily[20].Total != 10 {
		t.Fatalf("models: %+v", result.ModelUsage)
	}
	for _, table := range []string{"dialog", "knowledgebase"} {
		if err := db.Table(table).Where("tenant_id = ?", "tenant-a").Update("permission", "me").Error; err != nil {
			t.Fatal(err)
		}
	}
	private, err := loadDashboard(context.Background(), db, "tenant-a", "7d", now)
	if err != nil || len(private.Assistants)+len(private.Recall) != 0 || private.PeriodTokens != 35 || private.KnowledgeBases != 1 {
		t.Fatalf("private: %+v %v", private, err)
	}
	// Old replies remain in lifetime totals but not in the selected window.
	if err := db.Exec("UPDATE api_4_conversation_message SET created_at = ? WHERE conversation_id = ?", now.AddDate(0, 0, -8).Unix(), "api-chat").Error; err != nil {
		t.Fatal(err)
	}
	window, err := loadDashboard(context.Background(), db, "tenant-a", "7d", now)
	if err != nil || window.TotalTokens != 35 || window.PeriodTokens != 25 {
		t.Fatalf("lifetime/window mismatch: %+v %v", window, err)
	}
	for _, item := range []struct {
		tenant    string
		at        time.Time
		tokens    int
		estimated bool
	}{
		{"tenant-a", now, 40, false}, {"tenant-a", now, 6, true}, {"tenant-b", now, 800, false}, {"tenant-a", now.AddDate(0, 0, -8), 100, false},
	} {
		if err := recordEmbeddingUsage(db, item.tenant, "test-model", "", item.at, item.tokens, item.estimated); err != nil {
			t.Fatal(err)
		}
	}
	r, err := loadDashboard(context.Background(), db, "tenant-a", "7d", now)
	if err != nil {
		t.Fatal(err)
	}
	if r.PeriodTokens != 71 || r.TotalTokens != 181 || len(r.ModelUsage) != 2 || r.ModelUsage[1].Kind != "embedding" || r.ModelUsage[1].Daily[6].Calls != 2 || r.ModelUsage[1].Estimated != 6 || r.ModelUsage[1].Daily[6].Input != 46 || r.Trend[6].Embedding == nil || *r.Trend[6].Embedding != 2 || r.Trend[6].Calls != 1 {
		t.Fatalf("bad embedding usage: %+v", r)
	}

	if err := db.Exec("UPDATE dialog SET permission='team' WHERE id='own'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO conversation_message VALUES ('s1','assistant',1735722000,NULL,NULL,2,'{"reply_channel":"api"}'),('s1','assistant',1735722000,NULL,NULL,3,'{"reply_channel":"mcp"}'),('s1','assistant',1735722000,NULL,NULL,0,NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, tenant := range []string{"tenant-a", "tenant-a", "tenant-b"} {
		if err := incrementAPIReplies(db, tenant, "own", now); err != nil {
			t.Fatal(err)
		}
	}
	channels, err := loadDashboard(context.Background(), db, "tenant-a", "7d", now)
	if err != nil || channels.Trend[6].Replies != (replyCounts{Web: 1, API: 3, MCP: 1}) || channels.Trend[6].Calls != 5 || len(channels.Assistants) != 1 || channels.Assistants[0].Count != 5 {
		t.Fatalf("reply channels %+v %v", channels, err)
	}
}

func TestDashboardUsageTotalsAndInvalidData(t *testing.T) {
	in, out, total, known := dashboardUsage([]byte(`{"total_tokens":42}`))
	if in != 0 || out != 0 || total != 42 || !known {
		t.Fatal("total-only usage lost")
	}
	in, out, total, known = dashboardUsage([]byte(`{"prompt_tokens":8,"completion_tokens":2}`))
	if in != 8 || out != 2 || total != 10 || !known {
		t.Fatal("split usage lost")
	}
	_, _, total, known = dashboardUsage([]byte(`not json`))
	if total != 0 || known {
		t.Fatal("invalid usage counted")
	}
	_, _, total, known = dashboardUsage([]byte(`{"total_tokens":"unknown"}`))
	if total != 0 || known {
		t.Fatal("invalid token values must remain unknown")
	}
}

func TestDashboardModelBreakdown(t *testing.T) {
	raw := []byte(`{"models":[{"model":"a","prompt_tokens":2,"completion_tokens":1,"total_tokens":3},{"model":"b","prompt_tokens":3,"completion_tokens":1,"total_tokens":4}]}`)
	parts := dashboardModels(raw, tokenBucket{Input: 5, Output: 2, Total: 7})
	if len(parts) != 2 || parts[0].Model != "a" || parts[1].Model != "b" {
		t.Fatalf("unexpected split %v", parts)
	}
	parts = dashboardModels(raw, tokenBucket{Input: 6, Output: 2, Total: 8})
	if len(parts) != 1 || parts[0].Model != "" || parts[0].TotalTokens != 8 {
		t.Fatalf("mismatched breakdown must not double count %v", parts)
	}
}
