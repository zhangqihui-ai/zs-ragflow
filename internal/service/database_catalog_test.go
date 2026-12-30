package service

import (
	"ragflow/internal/entity"
	"testing"
)

func TestCatalogPreviewVersion(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.Connector{}, &entity.SyncLogs{}); err != nil {
		t.Fatal(err)
	}
	ctx := serviceTestContext(t, "author", "team")
	raw := `{"tables":[],"relations":[]}`
	c := entity.Connector{ID: "sql", Name: "orders", UserID: "author", TenantID: "team", Source: "mysql", Config: entity.ConnectorConfig{}, CatalogJSON: &raw, CatalogVersion: 3}
	if err := db.Create(&c).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := DatabaseRows(ctx, c.ID, "orders", "", 1, 20, 2); err != ErrPreviewVersion {
		t.Fatalf("stale preview: %v", err)
	}
	view, err := DatabaseSchema(ctx, c.ID, false)
	if err != nil || view.Version != 3 {
		t.Fatalf("current version %d: %v", view.Version, err)
	}
	if _, err := DatabaseRows(ctx, c.ID, "orders", "", 1, 20, view.Version); err == nil || err == ErrPreviewVersion {
		t.Fatalf("expected missing table, got %v", err)
	}
}

func TestCatalogMerge(t *testing.T) {
	old := entity.DatabaseCatalog{Version: 3, Tables: []entity.CatalogTable{
		{Name: "orders", Note: "订单", Fields: []entity.CatalogField{{Name: "id", Type: "int", Preview: "mask", Note: "编号"}}},
		{Name: "items", Fields: []entity.CatalogField{{Name: "order", Preview: "show"}}},
	}, Relations: []entity.CatalogRelation{{From: "orders", Field: "id", To: "items", Ref: "order", Kind: "1:N"}}}
	live := func() entity.DatabaseCatalog {
		return entity.DatabaseCatalog{Tables: []entity.CatalogTable{{Name: "orders", Fields: []entity.CatalogField{{Name: "id", Type: "bigint"}, {Name: "secret", Enabled: true, Preview: "show"}}}}}
	}
	cat, diff := mergeCatalog(old, live(), nil)
	f := cat.Tables[0].Fields
	if len(diff) != 4 || !cat.Tables[1].Missing || cat.Tables[0].Note != "订单" || f[0].Preview != "mask" || f[0].Note != "编号" || f[1].Enabled || f[1].Preview != "hide" {
		t.Fatalf("%+v %v", cat, diff)
	}
	if _, again := mergeCatalog(cat, live(), nil); len(again) != 0 {
		t.Fatal(again)
	}
	v := CatalogView{DatabaseCatalog: cat, Signature: schemaSignature(cat)}
	req := CatalogEdit{Scope: "all", Tables: cat.Tables, Signature: v.Signature}
	if editCatalog(&v, req) != errOldCatalog {
		t.Fatal("accepted stale version")
	}
	req.Version = 3
	req.Relations = []entity.CatalogRelation{{From: "orders", Field: "id", To: "orders", Ref: "secret", Kind: "1:1"}, {From: "orders", Field: "secret", To: "orders", Ref: "id", Kind: "1:1"}}
	if editCatalog(&v, req) == nil {
		t.Fatal("accepted reverse relation")
	}
	req.Relations = req.Relations[:1]
	if err := editCatalog(&v, req); err != nil {
		t.Fatal(err)
	}
}

func TestSyncFieldsIgnoresExcludedAndMissingTables(t *testing.T) {
	base := []entity.CatalogTable{
		{Name: "orders", Fields: []entity.CatalogField{{Name: "id", Enabled: true}}},
		{Name: "audit", Fields: []entity.CatalogField{{Name: "payload", Enabled: false}}},
		{Name: "dropped", Missing: true, Fields: []entity.CatalogField{{Name: "old", Enabled: false}}},
	}
	toggle := func(tableIdx int) []entity.CatalogTable {
		copyTables := make([]entity.CatalogTable, len(base))
		for i, tbl := range base {
			fields := append([]entity.CatalogField(nil), tbl.Fields...)
			copyTables[i] = tbl
			copyTables[i].Fields = fields
		}
		copyTables[tableIdx].Fields[0].Enabled = !copyTables[tableIdx].Fields[0].Enabled
		return copyTables
	}

	cases := []struct {
		name     string
		scope    string
		selected []string
	}{
		{name: "selected", scope: "selected", selected: []string{"orders"}},
		{name: "except", scope: "except", selected: []string{"audit"}},
		{name: "all", scope: "all"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := syncFields(base, tc.scope, tc.selected)
			if tc.scope != "all" {
				if after := syncFields(toggle(1), tc.scope, tc.selected); after != before {
					t.Fatalf("scope %s: toggling excluded table changed syncFields (%q -> %q)", tc.scope, before, after)
				}
			}
			if after := syncFields(toggle(2), tc.scope, tc.selected); after != before {
				t.Fatalf("scope %s: toggling missing table changed syncFields (%q -> %q)", tc.scope, before, after)
			}
			if after := syncFields(toggle(0), tc.scope, tc.selected); after == before {
				t.Fatalf("scope %s: toggling included table did not change syncFields", tc.scope)
			}
		})
	}
}
