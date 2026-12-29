package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"github.com/xuri/excelize/v2"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const WorkbookLimit = 12 << 20

type SheetField struct {
	Original string
	Name     string
	Label    string
	Type     string
	Inferred string
	Note     string
	Enabled  bool
	Invalid  int
	Examples []string
}
type Sheet struct {
	Name, Label, Note   string
	Header, Rows, Width int
	Fields              []SheetField
}
type BookVersion struct {
	Key, OutputKey, Filename string
	Number                   int
	Sheets                   []Sheet
}
type SheetRow struct {
	Line   int
	Values []string
}
type sheetData struct {
	Name  string
	Rows  []SheetRow
	Width int
}

func openWorkbook(data []byte) (*excelize.File, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("请上传未加密的 XLSX 文件")
	}
	var total uint64
	for _, f := range z.File {
		if f.UncompressedSize64 > 64<<20-total {
			return nil, errors.New("解压后超过 64 MiB")
		}
		total += f.UncompressedSize64
	}
	return excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 8 << 20})
}
func parseSheets(ctx context.Context, name string, data []byte) ([]sheetData, error) {
	if len(data) > WorkbookLimit {
		return nil, errors.New("文件超过 12 MiB")
	}
	var out []sheetData
	budget := 1000000
	add := func(s *sheetData, line int, row []string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if line > 20001 || len(row) > 256 {
			return errors.New("每张表最多 20001 行、256 列")
		}
		if len(row) > s.Width {
			budget -= (len(row) - s.Width) * len(s.Rows)
			s.Width = len(row)
		}
		budget -= max(1, s.Width)
		if budget < 0 {
			return errors.New("工作簿总单元格超过 100 万")
		}
		s.Rows = append(s.Rows, SheetRow{line, row})
		return nil
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv":
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, errors.New("请使用 UTF-8 编码的 CSV")
		}
		s := sheetData{Name: "CSV"}
		data = bytes.TrimPrefix(data, []byte{239, 187, 191})
		r := csv.NewReader(bytes.NewReader(data))
		r.FieldsPerRecord = -1
		next := 1
		for {
			start := r.InputOffset()
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			line, _ := r.FieldPos(0)
			previous := next
			for ; next < line; next++ {
				if err := add(&s, next, nil); err != nil {
					return nil, err
				}
			}
			if err := add(&s, line, row); err != nil {
				return nil, err
			}
			next = previous + bytes.Count(data[start:r.InputOffset()], []byte{10})
		}
		out = append(out, s)
	case ".xlsx":
		f, err := openWorkbook(data)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		for _, n := range f.GetSheetList() {
			s := sheetData{Name: n}
			rows, err := f.Rows(n)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				values, err := rows.Columns()
				if err != nil {
					return nil, err
				}
				if err = add(&s, len(s.Rows)+1, values); err != nil {
					return nil, err
				}
			}
			if err = rows.Error(); err != nil {
				return nil, err
			}
			rows.Close()
			out = append(out, s)
		}
	default:
		return nil, errors.New("仅支持 .xlsx 和 .csv")
	}
	if len(out) == 0 {
		return nil, errors.New("没有工作表")
	}
	return out, nil
}
func cell(row []string, i int) string {
	if i >= len(row) {
		return ""
	}
	return row[i]
}
func nonempty(row []string) bool {
	for _, v := range row {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}
func valueType(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	switch strings.ToLower(v) {
	case "true", "false", "是", "否":
		return "布尔值"
	}
	if len(v) > 1 && v[0] == '0' && v[1] >= '0' && v[1] <= '9' {
		return "文本"
	}
	if _, err := strconv.ParseInt(v, 10, 64); err == nil {
		return "整数"
	}
	if x, err := strconv.ParseFloat(v, 64); err == nil && !math.IsInf(x, 0) && !math.IsNaN(x) {
		return "小数"
	}
	for _, layout := range []string{"2006-01-02", "2006/1/2", "2006-01-02 15:04:05", "2006-01-02 15:04", time.RFC3339} {
		if _, err := time.Parse(layout, v); err == nil {
			if len(v) <= 10 {
				return "日期"
			}
			return "日期时间"
		}
	}
	return "文本"
}
func compatible(t, v string) bool {
	return t == "文本" || v == "" || t == v || t == "小数" && v == "整数" || t == "日期时间" && v == "日期"
}
func (s sheetData) schema(header int, old *Sheet, version bool) (Sheet, []string, error) {
	t := Sheet{Name: s.Name, Width: s.Width, Fields: []SheetField{}}
	var diff []string
	var head []string
	for _, r := range s.Rows {
		if nonempty(r.Values) && (header < 0 || header == r.Line) {
			header = r.Line
			head = r.Values
			break
		}
	}
	if header > 0 && head == nil {
		return t, nil, errors.New("请选择非空的原始行作为表头")
	}
	t.Header = max(0, header)
	names := map[string]int{}
	used := map[string]bool{}
	raw := make([]string, s.Width)
	for i := range raw {
		n := strings.TrimSpace(cell(head, i))
		if n == "" {
			n, _ = excelize.ColumnNumberToName(i + 1)
		}
		raw[i] = n
		names[n]++
	}
	inherited := 0
	matched := map[int]bool{}
	if old != nil {
		t.Label, t.Note = old.Label, old.Note
	}
	for i, n := range raw {
		key := n
		for j := 2; used[key]; j++ {
			key = fmt.Sprintf("%s_%d", n, j)
		}
		used[key] = true
		f := SheetField{Name: key, Enabled: true, Type: "自动"}
		idx := i
		if old != nil && version && header > 0 {
			idx = -1
			for k, c := range old.Fields {
				if c.Original == n {
					if idx >= 0 || names[n] > 1 {
						idx = -1
						diff = append(diff, "冲突 · 重名列 "+key+" 将使用默认设置")
						break
					}
					idx = k
				}
			}
		}
		if old != nil && idx >= 0 && idx < len(old.Fields) {
			f = old.Fields[idx]
			matched[idx] = true
			inherited++
		} else if version {
			diff = append(diff, "新增列 "+key)
		}
		f.Name = key
		f.Original = n
		f.Invalid = 0
		f.Examples = nil
		typ := ""
		for _, r := range s.Rows {
			if r.Line <= t.Header {
				continue
			}
			v := cell(r.Values, i)
			k := valueType(v)
			if typ == "" {
				typ = k
			} else if !compatible(typ, k) {
				if compatible(k, typ) {
					typ = k
				} else {
					typ = "文本"
				}
			}
			if f.Type != "自动" && !compatible(f.Type, k) {
				f.Invalid++
				if len(f.Examples) < 3 {
					f.Examples = append(f.Examples, fmt.Sprintf("第 %d 行 · %s", r.Line, v))
				}
			}
		}
		if typ == "" {
			typ = "文本"
		}
		if version && f.Inferred != "" && typ != f.Inferred {
			diff = append(diff, key+" 类型 "+f.Inferred+" → "+typ)
		}
		f.Inferred = typ
		t.Fields = append(t.Fields, f)
	}
	for _, r := range s.Rows {
		if r.Line > t.Header {
			t.Rows++
		}
	}
	if version && old != nil {
		for i, f := range old.Fields {
			if !matched[i] {
				diff = append(diff, "移除列 "+f.Name)
			}
		}
		diff = append(diff, fmt.Sprintf("%d → %d 行，继承 %d 列", old.Rows, t.Rows, inherited))
	}
	return t, diff, nil
}

// projectWorkbook builds a cleaned XLSX or UTF-8 CSV containing only rows after
// each sheet's configured Header and only columns marked Enabled.
func projectWorkbook(name string, sheets []sheetData, version BookVersion) ([]byte, error) {
	if len(sheets) != len(version.Sheets) {
		return nil, errors.New("工作表结构与原始文件不一致")
	}
	hasNonEmpty := false
	hasEnabled := false
	for i, s := range sheets {
		t := version.Sheets[i]
		if s.Width > 0 || t.Width > 0 {
			hasNonEmpty = true
		}
		for _, f := range t.Fields {
			if f.Enabled {
				hasEnabled = true
				break
			}
		}
	}
	if hasNonEmpty && !hasEnabled {
		return nil, errors.New("至少保留一个启用字段")
	}

	if strings.EqualFold(filepath.Ext(name), ".csv") {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		if len(sheets) > 0 {
			s := sheets[0]
			t := version.Sheets[0]
			var cols []int
			var header []string
			for j, f := range t.Fields {
				if f.Enabled {
					cols = append(cols, j)
					header = append(header, f.Name)
				}
			}
			if len(cols) > 0 {
				if err := w.Write(header); err != nil {
					return nil, err
				}
				for _, r := range s.Rows {
					if r.Line <= t.Header || !nonempty(r.Values) {
						continue
					}
					rec := make([]string, len(cols))
					for k, colIdx := range cols {
						rec[k] = cell(r.Values, colIdx)
					}
					if err := w.Write(rec); err != nil {
						return nil, err
					}
				}
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	f := excelize.NewFile()
	defer f.Close()
	written := 0
	for i, s := range sheets {
		t := version.Sheets[i]
		var cols []int
		for j, field := range t.Fields {
			if field.Enabled {
				cols = append(cols, j)
			}
		}
		if (s.Width > 0 || t.Width > 0) && len(cols) == 0 {
			continue
		}
		sheetName := s.Name
		if written == 0 {
			if err := f.SetSheetName("Sheet1", sheetName); err != nil {
				return nil, err
			}
		} else {
			if _, err := f.NewSheet(sheetName); err != nil {
				return nil, err
			}
		}
		written++
		if len(cols) == 0 {
			continue
		}
		for k, colIdx := range cols {
			pos, err := excelize.CoordinatesToCellName(k+1, 1)
			if err != nil {
				return nil, err
			}
			if err := f.SetCellStr(sheetName, pos, t.Fields[colIdx].Name); err != nil {
				return nil, err
			}
		}
		rowNum := 2
		for _, r := range s.Rows {
			if r.Line <= t.Header || !nonempty(r.Values) {
				continue
			}
			for k, colIdx := range cols {
				pos, err := excelize.CoordinatesToCellName(k+1, rowNum)
				if err != nil {
					return nil, err
				}
				if err := f.SetCellStr(sheetName, pos, cell(r.Values, colIdx)); err != nil {
					return nil, err
				}
			}
			rowNum++
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
