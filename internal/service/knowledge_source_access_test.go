package service

import (
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestKnowledgeSourceRoleChange(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.Workbook{}, &entity.Connector{}, &entity.SyncLogs{}); err != nil {
		t.Fatal(err)
	}
	ctx := serviceTestContext(t, "author", "team")
	catalog := `{"tables":[],"relations":[]}`
	for _, record := range []any{
		&entity.Connector{ID: "sql", Name: "orders", UserID: "author", TenantID: "team", Source: "mysql", Config: entity.ConnectorConfig{}, CatalogJSON: &catalog},
		&entity.File{ID: "book", ParentID: "storage", TenantID: "team", UserID: "author", CreatedBy: "author", Name: "orders.csv", SourceType: entity.WorkbookSource, Type: "doc"},
		&entity.Workbook{ID: "book", TenantID: "team", Owner: "author", Name: "orders.csv", Revision: 1, Current: `{"Sheets":[{"Name":"CSV","Fields":[{"Name":"cost","Invalid":1,"Examples":["sensitive"]}]}]}`},
	} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	if view, err := loadBook(ctx, "book"); err != nil || view.ReadOnly || len(view.Sheets[0].Fields[0].Examples) != 1 {
		t.Fatalf("author access: %v", err)
	}
	if _, _, err := databaseAccess(ctx, "sql", permission.OperationRead); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.UserTenant{}).Where("tenant_id=? AND user_id=?", "team", "author").Update("role", string(permission.RoleViewer)).Error; err != nil {
		t.Fatal(err)
	}
	view, err := loadBook(ctx, "book")
	if err != nil || !view.ReadOnly || len(view.Sheets[0].Fields[0].Examples) != 0 {
		t.Fatalf("viewer workbook: %v", err)
	}
	if _, err = Workbooks(ctx, "book", BookRequest{Action: "rows", Revision: 1}, WorkbookUpload{}); !isAccessDeniedOrHidden(err) {
		t.Fatalf("viewer rows: %v", err)
	}
	for _, kind := range []string{"book", "database"} {
		id := "book"
		if kind == "database" {
			id = "sql"
		}
		if _, err = WorkbookNotes(ctx, id, kind, BookRequest{Action: "xlsx"}, WorkbookUpload{}); !isAccessDeniedOrHidden(err) {
			t.Fatalf("viewer %s export: %v", kind, err)
		}
	}
	if _, err = DatabaseRows(ctx, "sql", "orders", "", 1, 10, 0); !isAccessDeniedOrHidden(err) {
		t.Fatalf("viewer raw preview: %v", err)
	}
	other := serviceTestContext(t, "author", "other")
	if _, err = loadBook(other, "book"); !isAccessDeniedOrHidden(err) {
		t.Fatalf("cross-workspace book: %v", err)
	}
	if _, err = DatabaseSchema(other, "sql", false); !isAccessDeniedOrHidden(err) {
		t.Fatalf("cross-workspace catalog: %v", err)
	}

	// Same-workspace normal/editor collaborator can view and edit workbooks (no longer creator-only).
	activeStatus := string(entity.StatusValid)
	editorPwd := "x"
	if err := db.Create(&entity.User{ID: "editor", Email: "editor@test.local", Nickname: "editor", Password: &editorPwd, Status: &activeStatus}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.UserTenant{ID: "ut-editor", UserID: "editor", TenantID: "team", Role: string(permission.RoleNormal), Status: &activeStatus}).Error; err != nil {
		t.Fatal(err)
	}
	editorCtx := serviceTestContext(t, "editor", "team")
	editorView, err := loadBook(editorCtx, "book")
	if err != nil || editorView.ReadOnly {
		t.Fatalf("editor collaborator should have write access to workspace workbook: view=%+v err=%v", editorView.ReadOnly, err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(editorCtx, permission.ResourceRef{Kind: permission.ResourceKindFile, ID: "book"}, permission.OperationUpdate); err != nil {
		t.Fatalf("editor should have OperationUpdate on workspace workbook: %v", err)
	}
}
