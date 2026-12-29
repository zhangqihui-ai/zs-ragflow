package connector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ragflow/internal/entity"
)

type catalogDB interface{ open() (*sql.DB, error) }

const mysqlCatalog = `SELECT c.TABLE_NAME,COALESCE(t.TABLE_COMMENT,''),t.TABLE_ROWS,c.COLUMN_NAME,c.COLUMN_TYPE,c.COLUMN_COMMENT,c.COLUMN_KEY='PRI',c.IS_NULLABLE='YES'
 FROM information_schema.COLUMNS c JOIN information_schema.TABLES t ON t.TABLE_SCHEMA=c.TABLE_SCHEMA AND t.TABLE_NAME=c.TABLE_NAME
 WHERE c.TABLE_SCHEMA=DATABASE() AND t.TABLE_TYPE='BASE TABLE' ORDER BY c.TABLE_NAME,c.ORDINAL_POSITION`
const mysqlKeys = `SELECT TABLE_NAME,COLUMN_NAME,REFERENCED_TABLE_NAME,REFERENCED_COLUMN_NAME,CONSTRAINT_NAME FROM information_schema.KEY_COLUMN_USAGE
 WHERE TABLE_SCHEMA=DATABASE() AND REFERENCED_TABLE_SCHEMA=DATABASE() AND REFERENCED_TABLE_NAME IS NOT NULL ORDER BY TABLE_NAME,CONSTRAINT_NAME,ORDINAL_POSITION`
const pgCatalog = `SELECT t.relname,coalesce(obj_description(t.oid,'pg_class'),''),nullif(t.reltuples::bigint,-1),a.attname,format_type(a.atttypid,a.atttypmod),coalesce(col_description(t.oid,a.attnum),''),
 EXISTS(SELECT 1 FROM pg_constraint pk WHERE pk.conrelid=t.oid AND pk.contype='p' AND a.attnum=ANY(pk.conkey)),NOT a.attnotnull
 FROM pg_catalog.pg_class t JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace JOIN pg_catalog.pg_attribute a ON a.attrelid=t.oid
 WHERE n.nspname='public' AND t.relkind IN ('r','p') AND a.attnum>0 AND NOT a.attisdropped AND has_table_privilege(t.oid,'SELECT') ORDER BY t.relname,a.attnum`
const pgKeys = `SELECT t.relname,a.attname,r.relname,b.attname,k.conname FROM pg_catalog.pg_constraint k
 JOIN pg_class t ON t.oid=k.conrelid JOIN pg_class r ON r.oid=k.confrelid
 CROSS JOIN LATERAL generate_subscripts(k.conkey,1) s(i)
 JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.conkey[s.i]
 JOIN pg_attribute b ON b.attrelid=r.oid AND b.attnum=k.confkey[s.i]
 WHERE k.contype='f' AND t.relnamespace='public'::regnamespace AND r.relnamespace=t.relnamespace AND has_table_privilege(t.oid,'SELECT') AND has_table_privilege(r.oid,'SELECT') ORDER BY t.relname,k.conname,s.i`

func openCatalog(conn Connector) (*sql.DB, bool, error) {
	driver, ok := conn.(catalogDB)
	if !ok {
		return nil, false, errors.New("unsupported database")
	}
	_, pg := conn.(*PostgreSQLConnector)
	db, err := driver.open()
	return db, pg, err
}
func InspectCatalog(ctx context.Context, conn Connector) (entity.DatabaseCatalog, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cat := entity.DatabaseCatalog{Tables: []entity.CatalogTable{}, Relations: []entity.CatalogRelation{}}
	db, pg, err := openCatalog(conn)
	if err != nil {
		return cat, err
	}
	defer db.Close()
	fields, keys := mysqlCatalog, mysqlKeys
	if pg {
		fields, keys = pgCatalog, pgKeys
	}
	rows, err := db.QueryContext(ctx, fields)
	if err != nil {
		return cat, err
	}
	defer rows.Close()
	for rows.Next() {
		var t entity.CatalogTable
		var f entity.CatalogField
		if err := rows.Scan(&t.Name, &t.Comment, &t.Rows, &f.Name, &f.Type, &f.Comment, &f.PK, &f.Nullable); err != nil {
			return cat, err
		}
		if len(cat.Tables) == 0 || cat.Tables[len(cat.Tables)-1].Name != t.Name {
			cat.Tables = append(cat.Tables, t)
		}
		f.Enabled = true
		f.Preview = "show"
		current := &cat.Tables[len(cat.Tables)-1]
		current.Fields = append(current.Fields, f)
	}
	if err := rows.Err(); err != nil {
		return cat, err
	}
	links, err := db.QueryContext(ctx, keys)
	if err != nil {
		return cat, err
	}
	defer links.Close()
	for links.Next() {
		r := entity.CatalogRelation{Physical: true, Kind: "N:1"}
		if err := links.Scan(&r.From, &r.Field, &r.To, &r.Ref, &r.Note); err != nil {
			return cat, err
		}
		cat.Relations = append(cat.Relations, r)
	}
	return cat, links.Err()
}

type Sample struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
	More    bool     `json:"more"`
}

const maxPreviewPage = 50

func sampleQuery(t entity.CatalogTable, pg bool, word string, page, size int) (string, []any, []string, error) {
	if page < 1 || page > maxPreviewPage || size < 1 || size > 100 || len(word) > 256 || t.Missing {
		return "", nil, nil, errors.New("invalid preview range")
	}
	quote := func(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
	prefix := ""
	if pg {
		quote = quotePostgresIdentifier
		prefix = `"public".`
	}
	var names, expr, where, order []string
	var args []any
	for _, f := range t.Fields {
		if f.Missing || f.Preview == "hide" {
			continue
		}
		col := quote(f.Name)
		if f.Preview == "mask" {
			expr = append(expr, "'******'")
			names = append(names, f.Name)
			continue
		}
		if f.Preview != "show" {
			continue
		}
		if f.PK {
			order = append(order, col)
		}
		names = append(names, f.Name)
		display := "LEFT(CAST(" + col + " AS CHAR),512)"
		if pg {
			display = "LEFT(CAST(" + col + " AS TEXT),512)"
		}
		expr = append(expr, display)
		if word != "" {
			args = append(args, word)
			if pg {
				where = append(where, fmt.Sprintf("strpos(lower(%s),lower($%d))>0", display, len(args)))
			} else {
				where = append(where, "LOCATE(LOWER(?),LOWER("+display+"))>0")
			}
		}
	}
	if len(names) == 0 {
		return "", nil, nil, errors.New("no visible columns")
	}
	query := "SELECT " + strings.Join(expr, ",") + " FROM " + prefix + quote(t.Name)
	if word != "" {
		if len(where) == 0 {
			query += " WHERE 1=0"
		} else {
			query += " WHERE " + strings.Join(where, " OR ")
		}
	}
	if len(order) > 0 {
		query += " ORDER BY " + strings.Join(order, ",")
	}
	return query + fmt.Sprintf(" LIMIT %d OFFSET %d", size+1, (page-1)*size), args, names, nil
}

func PreviewTable(ctx context.Context, conn Connector, t entity.CatalogTable, word string, page, size int) (Sample, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := Sample{Rows: [][]any{}}
	db, pg, err := openCatalog(conn)
	if err != nil {
		return out, err
	}
	defer db.Close()
	query, args, names, err := sampleQuery(t, pg, word, page, size)
	if err != nil {
		return out, err
	}
	out.Columns = names
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	budget := 2 << 20
	for rows.Next() {
		if len(out.Rows) == size {
			out.More = true
			break
		}
		values := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range ptrs {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return out, err
		}
		for i, v := range values {
			if v == nil {
				continue
			}
			value := fmt.Sprint(v)
			if b, ok := v.([]byte); ok {
				value = string(b)
			}
			if !utf8.ValidString(value) {
				value = "[二进制]"
			}
			budget -= len(value) + 4
			if budget < 0 {
				return Sample{}, errors.New("preview too large")
			}
			values[i] = value
		}
		out.Rows = append(out.Rows, values)
	}
	return out, rows.Err()
}

// A saved catalog is an allow-list. New tables and columns require confirmation.
type outputPolicy struct {
	scope    string
	selected map[string]bool
	fields   map[string]map[string]bool
}

func databasePolicy(config map[string]any) outputPolicy {
	scope, selected := entity.DatabaseSelection(config)
	return outputPolicy{scope: scope, selected: selected}
}
func (p *outputPolicy) setCatalog(cat entity.DatabaseCatalog) {
	p.fields = map[string]map[string]bool{}
	for _, t := range cat.Tables {
		if t.Missing {
			continue
		}
		enabled := map[string]bool{}
		for _, f := range t.Fields {
			if !f.Missing {
				enabled[f.Name] = f.Enabled
			}
		}
		p.fields[t.Name] = enabled
	}
}
func (p outputPolicy) includes(table string) bool {
	return (p.fields == nil || p.fields[table] != nil) && (p.scope == "" || entity.IncludesTable(p.scope, p.selected, table))
}
func (p outputPolicy) project(table string, columns, candidates []string) []string {
	allowed := map[string]bool{}
	for _, name := range columns {
		if table == "" || p.fields == nil || p.fields[table][name] {
			allowed[name] = true
		}
	}
	var out []string
	for _, name := range candidates {
		if allowed[name] {
			out = append(out, name)
		}
	}
	return out
}
