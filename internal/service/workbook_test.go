package service

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/storage"
)

func TestWorkbookVersion(t *testing.T) {
	v, _, err := buildVersion(t.Context(), WorkbookUpload{"test.csv", []byte("\ncode,title,title,\n001,\"a,b\nc\",x,2\n")}, BookVersion{})
	if err != nil {
		t.Fatal(err)
	}
	s := v.Sheets[0]
	if s.Header != 2 || s.Rows != 1 || s.Fields[0].Inferred != "文本" || s.Fields[2].Name != "title_2" || s.Fields[3].Name != "D" {
		t.Fatal(s)
	}
	s.Fields[0].Note = "编号"
	s.Fields[0].Enabled = false
	next, _, err := buildVersion(t.Context(), WorkbookUpload{"new.csv", []byte("\nother,code\n1,002")}, v)
	if err != nil || next.Sheets[0].Fields[1].Note != "编号" || next.Sheets[0].Fields[1].Enabled {
		t.Fatal(next, err)
	}
}
func TestWorkbookNotes(t *testing.T) {
	rows := noteRows{"表备注": {headings["表备注"], {"DB", "orders", "", "=备注"}}, "字段备注": {headings["字段备注"], {"DB", "orders", "id", "", "int", "", "否"}}}
	data, err := notesFile(rows)
	if err != nil {
		t.Fatal(err)
	}
	input, err := readNotes(WorkbookUpload{"n.xlsx", data})
	if err != nil {
		t.Fatal(err)
	}
	var name, note, fn, ft string
	on := true
	targets := map[noteKey]noteTarget{{"orders", ""}: {&name, &note, nil, ""}, {"orders", "id"}: {&fn, &ft, &on, "int"}}
	p, err := applyNotes(input, "DB", targets, false)
	if err != nil || len(p.Changes) != 1 || !on || note != "=备注" {
		t.Fatal(p, err)
	}
	delete(input, "字段备注")
	input["表备注"] = append(input["表备注"], []string{"DB", "orders", "", "冲突"})
	p, err = applyNotes(input, "DB", targets, true)
	if err != nil || len(p.Conflicts) != 1 {
		t.Fatal(p, err)
	}
}

func TestWorkbookSheets(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	if _, err := f.NewSheet("空表"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellStr("Sheet1", "A3", "编号"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellStr("Sheet1", "A4", "0007"); err != nil {
		t.Fatal(err)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := buildVersion(t.Context(), WorkbookUpload{"s.xlsx", buf.Bytes()}, BookVersion{})
	if err != nil || len(v.Sheets) != 2 || v.Sheets[0].Header != 3 || v.Sheets[0].Rows != 1 || v.Sheets[1].Width != 0 {
		t.Fatal(v, err)
	}
}

func TestProjectWorkbookCSVAndXLSX(t *testing.T) {
	// CSV with pre-header title row and one disabled column.
	rawCSV := []byte("Report Title\ncode,secret,amount\n001,s-1,100\n002,s-2,200\n")
	v, _, sheets, err := buildVersionWithSheets(t.Context(), WorkbookUpload{"orders.csv", rawCSV}, BookVersion{})
	if err != nil {
		t.Fatal(err)
	}
	v.Sheets[0].Header = 2
	v.Sheets[0], _, err = sheets[0].schema(2, &v.Sheets[0], false)
	if err != nil {
		t.Fatal(err)
	}
	v.Sheets[0].Fields[1].Enabled = false
	projected, err := projectWorkbook("orders.csv", sheets, v)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(bytes.NewReader(projected)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || len(recs[0]) != 2 || recs[0][0] != "code" || recs[0][1] != "amount" || recs[1][0] != "001" {
		t.Fatalf("unexpected projected csv: %#v", recs)
	}

	// Reject all columns disabled.
	v.Sheets[0].Fields[0].Enabled = false
	v.Sheets[0].Fields[2].Enabled = false
	if _, err := projectWorkbook("orders.csv", sheets, v); err == nil {
		t.Fatal("expected error when all columns are disabled")
	}

	// Multi-sheet XLSX: skip pre-header title row, drop disabled column, omit sheet with 0 enabled cols.
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetCellStr("Sheet1", "A1", "Title")
	_ = f.SetCellStr("Sheet1", "A2", "id")
	_ = f.SetCellStr("Sheet1", "B2", "secret")
	_ = f.SetCellStr("Sheet1", "A3", "1")
	_ = f.SetCellStr("Sheet1", "B3", "hidden")
	_, _ = f.NewSheet("HiddenSheet")
	_ = f.SetCellStr("HiddenSheet", "A1", "pwd")
	_ = f.SetCellStr("HiddenSheet", "A2", "abc")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	xv, _, xsheets, err := buildVersionWithSheets(t.Context(), WorkbookUpload{"multi.xlsx", buf.Bytes()}, BookVersion{})
	if err != nil {
		t.Fatal(err)
	}
	xv.Sheets[0], _, err = xsheets[0].schema(2, &xv.Sheets[0], false)
	if err != nil {
		t.Fatal(err)
	}
	xv.Sheets[0].Fields[1].Enabled = false
	xv.Sheets[1].Fields[0].Enabled = false
	xout, err := projectWorkbook("multi.xlsx", xsheets, xv)
	if err != nil {
		t.Fatal(err)
	}
	outFile, err := excelize.OpenReader(bytes.NewReader(xout))
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close()
	if got := outFile.GetSheetList(); len(got) != 1 || got[0] != "Sheet1" {
		t.Fatalf("unexpected sheets: %v", got)
	}
	xrows, err := outFile.GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(xrows) != 2 || len(xrows[0]) != 1 || xrows[0][0] != "id" || xrows[1][0] != "1" {
		t.Fatalf("unexpected xlsx rows: %#v", xrows)
	}
}

func TestWorkbookLifecycleSharedBucketQuotaAndProjection(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.Workbook{}); err != nil {
		t.Fatal(err)
	}
	mem := storage.NewMemoryStorage()
	factory := storage.GetStorageFactory()
	orig := factory.GetStorage()
	factory.SetStorage(mem)
	t.Cleanup(func() { factory.SetStorage(orig) })

	ctx := serviceTestContext(t, "author", "team")
	activeStatus := string(entity.StatusValid)
	teamName := "team"
	if err := db.Create(&entity.Tenant{ID: "team", Name: &teamName, Status: &activeStatus, StorageQuotaBytes: entity.DefaultWorkspaceQuotaBytes}).Error; err != nil {
		t.Fatal(err)
	}
	// 1. Create workbook -> uses deterministic 32-char shared tenant bucket and stores projected OutputKey.
	wantBucket := workbookBucket("team")
	if len(wantBucket) != 32 || wantBucket == "team" {
		t.Fatalf("invalid workbookBucket: %q", wantBucket)
	}
	if len(workbookBucket("8044cdd8401941d9a4c7c5dc87dfd216")) != 32 {
		t.Fatalf("workbookBucket must fit MySQL file.parent_id varchar(32)")
	}
	raw1 := []byte("code,secret,note\n001,topsecret,hello\n")
	res, err := Workbooks(ctx, "", BookRequest{Action: "create"}, WorkbookUpload{Name: "orders.csv", Data: raw1})
	if err != nil {
		t.Fatal(err)
	}
	bookID := res.(map[string]string)["id"]

	var fileRow entity.File
	if err := db.Where("id = ?", bookID).Take(&fileRow).Error; err != nil {
		t.Fatal(err)
	}
	if fileRow.ParentID != wantBucket {
		t.Fatalf("bucket = %q, want %q", fileRow.ParentID, wantBucket)
	}

	view, err := loadBook(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	if view.OutputKey == "" || view.OutputKey == view.Key || fileRow.Location == nil || *fileRow.Location != view.OutputKey {
		t.Fatalf("expected projected OutputKey on file.Location: file=%v view=%+v", fileRow.Location, view.BookVersion)
	}

	// 2. Disable "secret" column via settings -> re-projects OutputKey and filters rows/search.
	fields := append([]SheetField(nil), view.Sheets[0].Fields...)
	fields[1].Enabled = false
	if _, err := Workbooks(ctx, bookID, BookRequest{
		Action:   "settings",
		Revision: view.Revision,
		Sheet:    "CSV",
		Header:   1,
		Fields:   fields,
	}, WorkbookUpload{}); err != nil {
		t.Fatal(err)
	}
	view2, err := loadBook(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	projBytes, err := mem.Get(ctx, wantBucket, view2.OutputKey)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(projBytes), "topsecret") || !strings.Contains(string(projBytes), "001,hello") {
		t.Fatalf("projected file leaked disabled column: %q", string(projBytes))
	}

	// rows API hides disabled column and does not match disabled column search term.
	rowsRes, err := Workbooks(ctx, bookID, BookRequest{Action: "rows", Revision: view2.Revision, Sheet: "CSV", Page: 1, Word: "topsecret"}, WorkbookUpload{})
	if err != nil {
		t.Fatal(err)
	}
	if total := rowsRes.(map[string]any)["total"].(int); total != 0 {
		t.Fatalf("search matched disabled column: total=%d", total)
	}
	rowsAll, err := Workbooks(ctx, bookID, BookRequest{Action: "rows", Revision: view2.Revision, Sheet: "CSV", Page: 1}, WorkbookUpload{})
	if err != nil {
		t.Fatal(err)
	}
	gotRows := rowsAll.(map[string]any)["rows"].([]SheetRow)
	if len(gotRows) != 1 || len(gotRows[0].Values) != 2 || gotRows[0].Values[0] != "001" || gotRows[0].Values[1] != "hello" {
		t.Fatalf("rows preview should project enabled cols only: %#v", gotRows)
	}

	// 3. Quota enforcement rejects over-quota upload.
	if err := db.Model(&entity.Tenant{}).Where("id = ?", "team").Update("storage_quota_bytes", 10).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := Workbooks(ctx, "", BookRequest{Action: "create"}, WorkbookUpload{Name: "big.csv", Data: []byte("a,b\n1234567890,abcdefghij\n")}); err == nil {
		t.Fatal("expected storage quota error")
	}

	// 4. Undo restores previous version cleanly.
	if err := db.Model(&entity.Tenant{}).Where("id = ?", "team").Update("storage_quota_bytes", entity.DefaultWorkspaceQuotaBytes).Error; err != nil {
		t.Fatal(err)
	}
	raw2 := []byte("code,amount\n999,500\n")
	prevRes, err := Workbooks(ctx, bookID, BookRequest{Action: "preview", Revision: view2.Revision}, WorkbookUpload{Name: "orders_v2.csv", Data: raw2})
	if err != nil {
		t.Fatal(err)
	}
	sig := prevRes.(map[string]any)["signature"].(string)
	if _, err := Workbooks(ctx, bookID, BookRequest{Action: "activate", Revision: view2.Revision, Signature: sig, Confirm: true}, WorkbookUpload{Name: "orders_v2.csv", Data: raw2}); err != nil {
		t.Fatal(err)
	}
	view3, err := loadBook(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Workbooks(ctx, bookID, BookRequest{Action: "undo", Revision: view3.Revision, Confirm: true}, WorkbookUpload{}); err != nil {
		t.Fatal(err)
	}
	var afterFile entity.File
	if err := db.Where("id = ?", bookID).Take(&afterFile).Error; err != nil {
		t.Fatal(err)
	}
	restoredBytes, err := mem.Get(ctx, wantBucket, *afterFile.Location)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(restoredBytes), "001,hello") || strings.Contains(string(restoredBytes), "topsecret") {
		t.Fatalf("undo did not restore projected v1: %q", string(restoredBytes))
	}
	// Ensure notes JSON apply with enabled=true re-projects too.
	view4, _ := loadBook(ctx, bookID)
	var curVer BookVersion
	_ = json.Unmarshal([]byte(view4.Current), &curVer)
	if curVer.OutputKey == "" {
		t.Fatal("expected OutputKey after undo")
	}
	_ = dao.DB
}
