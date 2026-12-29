package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/xuri/excelize/v2"
	"path/filepath"
	"ragflow/internal/permission"
	"strings"
)

type noteRows map[string][][]string

var headings = map[string][]string{"表备注": {"来源", "表名", "表中文名", "表备注"}, "字段备注": {"来源", "表名", "字段名", "字段中文名", "字段类型", "字段备注", "字段启用"}}

type noteTarget struct {
	label, note *string
	enabled     *bool
	kind        string
}
type noteKey struct{ table, field string }
type NotePreview struct {
	Changes, Skipped, Conflicts []string
	Signature                   string
	Version                     int64
	File                        []byte
}

func notesFile(rows noteRows) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	style, err := f.NewStyle(&excelize.Style{Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E5E7EB"}}})
	if err != nil {
		return nil, err
	}
	for _, n := range []string{"表备注", "字段备注"} {
		if n == "表备注" {
			err = f.SetSheetName("Sheet1", n)
		} else {
			_, err = f.NewSheet(n)
		}
		if err != nil {
			return nil, err
		}
		for i, row := range rows[n] {
			for j, value := range row {
				pos, _ := excelize.CoordinatesToCellName(j+1, i+1)
				if len([]rune(value)) > 32767 {
					return nil, errors.New("备注超过 Excel 单元格限制")
				}
				if err = f.SetCellStr(n, pos, value); err != nil {
					return nil, err
				}
			}
		}
		for j := range headings[n] {
			col, _ := excelize.ColumnNumberToName(j + 1)
			f.SetColWidth(n, col, col, 24)
			if j < 2 || n == "字段备注" && (j == 2 || j == 4) {
				f.SetCellStyle(n, col+"1", fmt.Sprint(col, len(rows[n])), style)
			}
		}
		if n == "字段备注" {
			dv := excelize.NewDataValidation(true)
			dv.Sqref = "G2:G1048576"
			if err = dv.SetDropList([]string{"是", "否"}); err != nil {
				return nil, err
			}
			if err = f.AddDataValidation(n, dv); err != nil {
				return nil, err
			}
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
func readNotes(u WorkbookUpload) (noteRows, error) {
	rows := noteRows{}
	if strings.EqualFold(filepath.Ext(u.Name), ".json") {
		err := json.Unmarshal(u.Data, &rows)
		return rows, err
	}
	f, err := openWorkbook(u.Data)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for _, n := range f.GetSheetList() {
		if headings[n] == nil {
			continue
		}
		it, e := f.Rows(n)
		if e != nil {
			return nil, e
		}
		for it.Next() {
			row, e := it.Columns()
			if e != nil {
				return nil, e
			}
			if len(rows[n]) > 100000 || len(row) > len(headings[n]) {
				return nil, errors.New("模板超出行列限制")
			}
			rows[n] = append(rows[n], row)
		}
		if e = it.Error(); e != nil {
			return nil, e
		}
		it.Close()
	}
	return rows, nil
}
func applyNotes(rows noteRows, name string, targets map[noteKey]noteTarget, enabled bool) (NotePreview, error) {
	var p NotePreview
	seen := map[*string]string{}
	flags := map[*bool]string{}
	if rows["表备注"] == nil && rows["字段备注"] == nil {
		return p, errors.New("未找到表备注或字段备注，请重新导出双 Sheet 模板")
	}
	for _, n := range []string{"表备注", "字段备注"} {
		sheet, ok := rows[n]
		if !ok {
			continue
		}
		if len(sheet) == 0 || strings.Join(sheet[0], "|") != strings.Join(headings[n], "|") {
			return p, errors.New(n + " 表头不正确，请重新导出模板")
		}
		for i, row := range sheet[1:] {
			if !nonempty(row) {
				continue
			}
			key := noteKey{table: cell(row, 1)}
			idx := 2
			if n == "字段备注" {
				key.field = cell(row, 2)
				idx = 3
			}
			at := fmt.Sprintf("%s 第 %d 行 %s %s", n, i+2, key.table, key.field)
			target, ok := targets[key]
			if !ok || cell(row, 0) != name || idx == 3 && key.field == "" {
				p.Skipped = append(p.Skipped, at+" 来源、表或字段不匹配")
				continue
			}
			if idx == 3 && cell(row, 4) != "" && cell(row, 4) != target.kind {
				p.Skipped = append(p.Skipped, at+" 字段类型不匹配")
				continue
			}
			for j, dest := range []*string{target.label, target.note} {
				col := idx + j
				if idx == 3 && j == 1 {
					col++
				}
				value := cell(row, col)
				if strings.TrimSpace(value) == "" {
					continue
				}
				where := at + " " + headings[n][col]
				if first, exists := seen[dest]; exists {
					if *dest != value {
						p.Conflicts = append(p.Conflicts, first+"「"+*dest+"」与 "+where+"「"+value+"」")
					}
					continue
				}
				seen[dest] = where
				if value != *dest {
					p.Changes = append(p.Changes, where+"「"+*dest+"」→「"+value+"」")
					*dest = value
				}
			}
			if enabled && idx == 3 && cell(row, 6) != "" {
				val := cell(row, 6)
				if val != "是" && val != "否" {
					p.Conflicts = append(p.Conflicts, at+" 字段启用仅接受是或否")
					continue
				}
				flag := val == "是"
				if first, ok := flags[target.enabled]; ok && flag != *target.enabled {
					p.Conflicts = append(p.Conflicts, first+" 与 "+at+" 字段启用 "+val)
					continue
				}
				flags[target.enabled] = at + " 字段启用 " + val
				if flag != *target.enabled {
					p.Changes = append(p.Changes, at+" 字段启用 "+yesNo(*target.enabled)+" → "+val)
					*target.enabled = flag
				}
			}
		}
	}
	return p, nil
}
func yesNo(b bool) string {
	if b {
		return "是"
	}
	return "否"
}
func WorkbookNotes(ctx context.Context, id, kind string, r BookRequest, u WorkbookUpload) (NotePreview, error) {
	var p NotePreview
	var name string
	var ver int64
	var sig string
	targets := map[noteKey]noteTarget{}
	rows := noteRows{"表备注": {headings["表备注"]}, "字段备注": {headings["字段备注"]}}
	add := func(k noteKey, t noteTarget) {
		targets[k] = t
		if k.field == "" {
			rows["表备注"] = append(rows["表备注"], []string{name, k.table, *t.label, *t.note})
		} else {
			rows["字段备注"] = append(rows["字段备注"], []string{name, k.table, k.field, *t.label, t.kind, *t.note, yesNo(*t.enabled)})
		}
	}
	var save func() error
	if kind == "database" {
		c, _, err := databaseAccess(ctx, id, permission.OperationUpdate)
		if err != nil {
			return p, err
		}
		v, err := inspectDatabase(ctx, c, false)
		if err != nil {
			return p, err
		}
		name = c.Name
		ver = v.Version
		sig = v.Signature
		for i := range v.Tables {
			t := &v.Tables[i]
			if t.Missing {
				continue
			}
			add(noteKey{t.Name, ""}, noteTarget{&t.Label, &t.Note, nil, ""})
			for j := range t.Fields {
				f := &t.Fields[j]
				if !f.Missing {
					add(noteKey{t.Name, f.Name}, noteTarget{&f.Label, &f.Note, &f.Enabled, f.Type})
				}
			}
		}
		save = func() error {
			return SaveDatabaseSchema(ctx, id, CatalogEdit{Version: v.Version, Signature: v.Signature, Tables: v.Tables, Relations: v.Relations, Scope: v.Scope, Selected: v.Selected})
		}
	} else {
		b, err := loadBook(ctx, id)
		if err != nil {
			return p, err
		}
		if b.ReadOnly {
			return p, permission.ErrPermissionDenied
		}
		name = b.Name
		ver = b.Revision
		for i := range b.Sheets {
			t := &b.Sheets[i]
			add(noteKey{t.Name, ""}, noteTarget{&t.Label, &t.Note, nil, ""})
			for j := range t.Fields {
				f := &t.Fields[j]
				typ := f.Type
				if typ == "自动" {
					typ = f.Inferred
				}
				add(noteKey{t.Name, f.Name}, noteTarget{&f.Label, &f.Note, &f.Enabled, typ})
			}
		}
		save = func() error {
			if r.Confirm {
				return b.reprojectAndPersist(ctx)
			}
			return b.persist(ctx, false, -1)
		}
	}
	var err error
	switch r.Action {
	case "xlsx":
		p.File, err = notesFile(rows)
		return p, err
	case "json":
		p.File, err = json.MarshalIndent(rows, "", "  ")
		return p, err
	}
	input, err := readNotes(u)
	if err != nil {
		return p, err
	}
	p, err = applyNotes(input, name, targets, r.Confirm)
	if err != nil {
		return p, err
	}
	p.Version = ver
	p.Signature = Hash128(fmt.Sprint(id, ver, sig, r.Confirm, string(u.Data)))
	if r.Action == "apply" {
		if r.Signature != p.Signature || r.Revision != ver || len(p.Conflicts) > 0 || len(p.Changes) == 0 {
			return p, staleBook
		}
		err = save()
	}
	return p, err
}
