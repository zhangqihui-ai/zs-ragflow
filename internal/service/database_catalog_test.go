package service

import (
	"ragflow/internal/entity"
	"testing"
)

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
