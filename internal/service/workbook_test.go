package service

import (
	"github.com/xuri/excelize/v2"
	"testing"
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
