package connector

import (
	"github.com/DATA-DOG/go-sqlmock"
	"ragflow/internal/entity"
	"regexp"
	"strings"
	"testing"
)

func TestCatalogSampleQuery(t *testing.T) {
	table := entity.CatalogTable{Name: "order", Fields: []entity.CatalogField{{Name: "title", Preview: "show"}, {Name: "hidden", Preview: "hide"}, {Name: "email", Preview: "mask"}}}
	for _, pg := range []bool{true, false} {
		q, args, names, err := sampleQuery(table, pg, "needle", 2, 10)
		if err != nil || strings.Contains(q, "needle") || len(args) != 1 || strings.Contains(q, "email") || strings.Contains(q, "hidden") || len(names) != 2 || !strings.Contains(q, "LIMIT 11 OFFSET 10") {
			t.Fatalf("preview %s %v %v", q, args, err)
		}
		if _, _, _, err := sampleQuery(table, pg, "", maxPreviewPage, 10); err != nil {
			t.Fatalf("expected page %d to succeed (pg=%v): %v", maxPreviewPage, pg, err)
		}
		if _, _, _, err := sampleQuery(table, pg, "", maxPreviewPage+1, 10); err == nil {
			t.Fatalf("expected page %d to be rejected (pg=%v)", maxPreviewPage+1, pg)
		}
	}
}
func TestCatalogMySQLProjection(t *testing.T) {
	c := newFixtureMySQLConnector(t, map[string]any{"max_rows_per_file": 10, "host": "db", "database": "test", "table_scope": "except", "tables": []string{"users"}}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery("SHOW TABLES").WillReturnRows(sqlmock.NewRows([]string{"Tables"}).AddRow("users").AddRow("orders"))
		rows := sqlmock.NewRows([]string{"id", "title", "secret"})
		for i := 0; i < 24; i++ {
			rows.AddRow(i, "ok", "private")
		}
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders")).WillReturnRows(rows)
	})
	c.setCatalog(entity.DatabaseCatalog{Tables: []entity.CatalogTable{{Name: "orders", Fields: []entity.CatalogField{{Name: "title", Enabled: true}, {Name: "secret"}}}, {Name: "users"}}})
	session, err := c.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	docs, _ := collectAllSyncDocs(t, session)
	if len(docs) != 3 {
		t.Fatalf("docs=%d", len(docs))
	}
	for i, d := range docs {
		rows := readXLSXRows(t, d.Blob, "orders")
		if len(rows) != []int{11, 11, 5}[i] || len(rows[0]) != 1 || rows[0][0] != "title" {
			t.Fatalf("%v", rows)
		}
	}
	c.contentColumns = []string{"absent"}
	if len(c.tableExportColumns([]string{"secret"})) != 0 {
		t.Fatal("unexpected unfiltered export")
	}
	if databasePolicy(map[string]any{"table_scope": "selected"}).includes("orders") {
		t.Fatal("empty selection must stop")
	}
}

func TestCatalogPolicyRequiresConfirmedNewTables(t *testing.T) {
	cat := entity.DatabaseCatalog{
		Tables: []entity.CatalogTable{
			{Name: "orders"},
			{Name: "users"},
		},
	}
	for _, scope := range []string{"all", "except", "selected"} {
		cfg := map[string]any{"table_scope": scope}
		if scope == "except" {
			cfg["tables"] = []string{"users"}
		} else if scope == "selected" {
			cfg["tables"] = []string{"orders"}
		}
		p := databasePolicy(cfg)
		p.setCatalog(cat)
		if p.includes("new_table") {
			t.Fatalf("scope %q must not include unconfirmed table before schema refresh", scope)
		}
		if !p.includes("orders") {
			t.Fatalf("scope %q should include confirmed orders table", scope)
		}
		if scope == "except" && p.includes("users") {
			t.Fatalf("except scope must exclude users")
		}
	}
}

func TestCatalogNoImplicitControlColumns(t *testing.T) {
	c := newFixtureMySQLConnector(t, map[string]any{"host": "db", "database": "test", "query": "SELECT id FROM orders", "id_column": "id", "sync_mode": "row"}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(5))
	})
	session, err := c.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if _, err = session.NextBatch(t.Context()); err == nil || !strings.Contains(err.Error(), "内容列") {
		t.Fatalf("expected blocked output, got %v", err)
	}
}
