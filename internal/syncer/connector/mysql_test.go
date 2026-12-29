//
// Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package connector

import (
	"bytes"
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-sql-driver/mysql"
	"github.com/xuri/excelize/v2"
)

func newFixtureMySQLConnector(t *testing.T, config map[string]any, expect func(mock sqlmock.Sqlmock)) *MySQLConnector {
	t.Helper()
	if config == nil {
		config = map[string]any{
			"host":     "127.0.0.1",
			"port":     "3306",
			"database": "mydb",
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}
	}
	connector, err := NewMySQLConnector(config)
	if err != nil {
		t.Fatalf("NewMySQLConnector failed: %v", err)
	}
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("sqlmock.New failed: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet sqlmock expectations: %v", err)
		}
	})
	connector.openDB = func(dsn string) (*sql.DB, error) {
		return db, nil
	}
	if expect != nil {
		expect(mock)
	}
	return connector
}

// TestMySQLConnectorOpenSyncCustomQuery verifies a custom query produces documents.
func TestMySQLConnectorOpenSyncCustomQuery(t *testing.T) {
	query := "SELECT * FROM products WHERE status = 'active'"
	updatedAt := mustTime(t, "2026-01-02T03:04:05Z")
	expected := "SELECT * FROM (SELECT * FROM products WHERE status = 'active') AS ragflow_src ORDER BY ragflow_src.id ASC"
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":             "127.0.0.1",
		"port":             "3306",
		"database":         "mydb",
		"sync_mode":        "row",
		"query":            query,
		"content_columns":  "title,description",
		"metadata_columns": "id,category,updated_at",
		"id_column":        "id",
		"timestamp_column": "updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"id", "title", "description", "category", "updated_at"}).
				AddRow(7, "Hello/World", "Some body", "news", updatedAt),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 {
		t.Fatalf("documents len = %d, want 1", len(batch.Documents))
	}
	doc := batch.Documents[0]
	if doc.SourceID != "mysql:mydb:7" {
		t.Fatalf("source id = %q", doc.SourceID)
	}
	if doc.SemanticIdentifier != "Hello/World" {
		t.Fatalf("semantic identifier = %q", doc.SemanticIdentifier)
	}
	if doc.Extension != ".txt" {
		t.Fatalf("extension = %q", doc.Extension)
	}
	blob := string(doc.Blob)
	if !strings.Contains(blob, "【title】:\nHello/World") || !strings.Contains(blob, "【description】:\nSome body") {
		t.Fatalf("blob = %q", blob)
	}
	if !doc.UpdatedAt.Equal(updatedAt) {
		t.Fatalf("updated at = %s", doc.UpdatedAt)
	}
	if doc.Metadata["category"] != "news" || doc.Metadata["id"] != "7" {
		t.Fatalf("metadata = %v", doc.Metadata)
	}
	if doc.Metadata["updated_at"] != updatedAt.Format(time.RFC3339) {
		t.Fatalf("metadata updated_at = %v", doc.Metadata["updated_at"])
	}
	if doc.Fingerprint == "" {
		t.Fatalf("fingerprint is empty")
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorOpenSyncIncrementalWindow verifies the timestamp filter SQL.
func TestMySQLConnectorOpenSyncIncrementalWindow(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":             "127.0.0.1",
		"port":             3306,
		"database":         "mydb",
		"sync_mode":        "row",
		"query":            "SELECT * FROM products",
		"id_column":        "id",
		"timestamp_column": "updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT * FROM (SELECT * FROM products) AS ragflow_src " +
			"WHERE ragflow_src.updated_at >= '2026-01-01 00:00:00' AND ragflow_src.updated_at <= '2026-01-02 00:00:00' " +
			"ORDER BY ragflow_src.updated_at ASC, ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"title", "updated_at"}).AddRow("report", mustTime(t, "2026-01-01T12:00:00Z")),
		)
	})

	start := mustTime(t, "2026-01-01T00:00:00Z")
	end := mustTime(t, "2026-01-02T00:00:00Z")
	session, err := connector.OpenSync(t.Context(), SyncRequest{WindowStart: &start, WindowEnd: end})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 {
		t.Fatalf("documents len = %d, want 1", len(batch.Documents))
	}
}

// TestMySQLConnectorOpenSyncAllTables verifies SHOW TABLES expands to per-table queries.
func TestMySQLConnectorOpenSyncAllTables(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
			sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("products").AddRow("orders"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM orders) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}).AddRow(2, "Order"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "Product"),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	var ids []string
	for {
		batch, err := session.NextBatch(context.Background())
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("NextBatch failed: %v", err)
		}
		for _, doc := range batch.Documents {
			ids = append(ids, doc.SourceID)
		}
	}
	if len(ids) != 2 || ids[0] != "mysql:mydb:2" || ids[1] != "mysql:mydb:1" {
		t.Fatalf("source ids = %v", ids)
	}
}

// TestMySQLConnectorOpenPrune verifies the slim query and Python-compatible IDs.
func TestMySQLConnectorOpenPrune(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":            "127.0.0.1",
		"port":            3306,
		"database":        "mydb",
		"sync_mode":       "row",
		"query":           "SELECT * FROM products",
		"content_columns": "title,description",
		"id_column":       "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT ragflow_src.id FROM (SELECT * FROM products) AS ragflow_src"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"id"}).AddRow(3).AddRow(4),
		)
	})

	session, err := connector.OpenPrune(t.Context(), PruneRequest{})
	if err != nil {
		t.Fatalf("OpenPrune failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 2 ||
		batch.Documents[0].SourceID != "mysql:mydb:3" ||
		batch.Documents[1].SourceID != "mysql:mydb:4" {
		t.Fatalf("slim documents = %+v", batch.Documents)
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorMD5FallbackID verifies the content-hash document id.
func TestMySQLConnectorMD5FallbackID(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":            "127.0.0.1",
		"port":            3306,
		"database":        "mydb",
		"sync_mode":       "row",
		"query":           "SELECT * FROM products",
		"content_columns": "title,description",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM products")).WillReturnRows(
			sqlmock.NewRows([]string{"title", "description"}).AddRow("Hello", "World"),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 {
		t.Fatalf("documents len = %d, want 1", len(batch.Documents))
	}
	content := "【title】:\nHello\n\n【description】:\nWorld"
	sum := md5.Sum([]byte(content))
	want := "mysql:mydb:" + hex.EncodeToString(sum[:])
	if batch.Documents[0].SourceID != want {
		t.Fatalf("source id = %q, want %q", batch.Documents[0].SourceID, want)
	}
}

// TestMySQLConnectorValidate verifies the connection probe and failure paths.
func TestMySQLConnectorValidate(t *testing.T) {
	connector := newFixtureMySQLConnector(t, nil, func(mock sqlmock.Sqlmock) {
		mock.ExpectPing()
	})
	if err := connector.Validate(context.Background()); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	missing := newFixtureMySQLConnector(t, map[string]any{
		"host":     "127.0.0.1",
		"port":     3306,
		"database": "mydb",
		"credentials": map[string]any{
			"username": "",
			"password": "secret",
		},
	}, nil)
	if err := missing.Validate(context.Background()); err == nil || !strings.Contains(err.Error(), "username") {
		t.Fatalf("Validate error = %v", err)
	}
}

// TestMySQLConnectorSanitizeQuery verifies markdown fence tolerance.
func TestMySQLConnectorSanitizeQuery(t *testing.T) {
	connector := &MySQLConnector{}
	cases := []struct {
		in   string
		want string
	}{
		{in: "SELECT * FROM t", want: "SELECT * FROM t"},
		{in: "```sql\nSELECT * FROM t\n```", want: "SELECT * FROM t"},
		{in: "sql\nSELECT * FROM t", want: "SELECT * FROM t"},
		{in: "   ", want: ""},
	}
	for _, tc := range cases {
		if got := connector.sanitizeQuery(tc.in); got != tc.want {
			t.Fatalf("sanitizeQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestMySQLConnectorStripOrderBy verifies trailing top-level ORDER BY removal.
func TestMySQLConnectorStripOrderBy(t *testing.T) {
	connector := &MySQLConnector{}
	cases := []struct {
		in   string
		want string
	}{
		{in: "SELECT * FROM t ORDER BY id", want: "SELECT * FROM t"},
		{in: "SELECT ROW_NUMBER() OVER (ORDER BY id) FROM t", want: "SELECT ROW_NUMBER() OVER (ORDER BY id) FROM t"},
		{in: "SELECT * FROM t", want: "SELECT * FROM t"},
	}
	for _, tc := range cases {
		if got := connector.stripOrderBy(tc.in); got != tc.want {
			t.Fatalf("stripOrderBy(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestMySQLConnectorFileExtension verifies file_extension parsing and its
// ".txt" default.
func TestMySQLConnectorFileExtension(t *testing.T) {
	cases := []struct {
		name   string
		config any
		want   string
	}{
		{"default", nil, ".txt"},
		{"with dot", ".html", ".html"},
		{"no dot", "md", "md"},
		{"blank", "   ", ".txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connector, err := NewMySQLConnector(map[string]any{"file_extension": tc.config})
			if err != nil {
				t.Fatalf("NewMySQLConnector failed: %v", err)
			}
			if connector.fileExtension != tc.want {
				t.Fatalf("fileExtension = %q, want %q", connector.fileExtension, tc.want)
			}
		})
	}
}

// TestMySQLConnectorOpenSyncCustomFileExtension verifies a configured file
// extension is applied to produced documents.
func TestMySQLConnectorOpenSyncCustomFileExtension(t *testing.T) {
	query := "SELECT * FROM products WHERE status = 'active'"
	expected := "SELECT * FROM (SELECT * FROM products WHERE status = 'active') AS ragflow_src ORDER BY ragflow_src.id ASC"
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":            "127.0.0.1",
		"port":            "3306",
		"database":        "mydb",
		"sync_mode":       "row",
		"query":           query,
		"content_columns": "title,description",
		"id_column":       "id",
		"file_extension":  ".html",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"id", "title", "description"}).
				AddRow(7, "Hello", "World"),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 {
		t.Fatalf("documents len = %d, want 1", len(batch.Documents))
	}
	if doc := batch.Documents[0]; doc.Extension != ".html" {
		t.Fatalf("extension = %q, want %q", doc.Extension, ".html")
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorOpenSyncCheckpointEmitted verifies ordered sync batches
// carry a resume checkpoint.
func TestMySQLConnectorOpenSyncCheckpointEmitted(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":             "127.0.0.1",
		"port":             3306,
		"database":         "mydb",
		"sync_mode":        "row",
		"query":            "SELECT * FROM products",
		"id_column":        "id",
		"timestamp_column": "updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT * FROM (SELECT * FROM products) AS ragflow_src " +
			"WHERE ragflow_src.updated_at >= '2026-01-01 00:00:00' AND ragflow_src.updated_at <= '2026-01-02 00:00:00' " +
			"ORDER BY ragflow_src.updated_at ASC, ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"title", "id", "updated_at"}).
				AddRow("report", 1, mustTime(t, "2026-01-01T12:00:00Z")).
				AddRow("report", 2, mustTime(t, "2026-01-01T13:00:00Z")),
		)
	})

	start := mustTime(t, "2026-01-01T00:00:00Z")
	end := mustTime(t, "2026-01-02T00:00:00Z")
	session, err := connector.OpenSync(t.Context(), SyncRequest{WindowStart: &start, WindowEnd: end})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 2 {
		t.Fatalf("documents len = %d, want 2", len(batch.Documents))
	}
	if batch.Checkpoint == nil {
		t.Fatalf("checkpoint is nil, want resume checkpoint")
	}
	if batch.Checkpoint.SourceID != "mysql:mydb:2" {
		t.Fatalf("checkpoint source id = %q, want %q", batch.Checkpoint.SourceID, "mysql:mydb:2")
	}
	cursor, err := parseRDBMSCursor(batch.Checkpoint.Cursor)
	if err != nil {
		t.Fatalf("parse cursor: %v", err)
	}
	if cursor.Query != "" || cursor.Order != "updated_at,id" || cursor.SourceID != "mysql:mydb:2" {
		t.Fatalf("cursor = %+v", cursor)
	}
}

// TestMySQLConnectorOpenSyncResumeSkipsToAnchor verifies a full sync resumes
// from the committed anchor instead of re-emitting earlier rows.
func TestMySQLConnectorOpenSyncResumeSkipsToAnchor(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"query":     "SELECT * FROM products",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "A").AddRow(2, "B").AddRow(3, "C"),
		)
	})

	anchor := "mysql:mydb:1"
	session, err := connector.OpenSync(t.Context(), SyncRequest{
		FromBeginning: true,
		Resume:        &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "id", anchor), SourceID: anchor},
	})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 2 ||
		batch.Documents[0].SourceID != "mysql:mydb:2" ||
		batch.Documents[1].SourceID != "mysql:mydb:3" {
		t.Fatalf("documents = %+v", batch.Documents)
	}
	if batch.Checkpoint == nil || batch.Checkpoint.SourceID != "mysql:mydb:3" {
		t.Fatalf("checkpoint = %+v", batch.Checkpoint)
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorOpenSyncResumeMultiTable verifies a resume skips tables
// before the anchor's table without executing them.
func TestMySQLConnectorOpenSyncResumeMultiTable(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
			sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("products").AddRow("orders"),
		)
		// Tables run sorted (orders, products), and the anchor is in the last
		// table, so orders is skipped without being executed.
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "P1").AddRow(3, "P3"),
		)
	})

	anchor := "mysql:mydb:1"
	session, err := connector.OpenSync(t.Context(), SyncRequest{
		FromBeginning: true,
		Resume:        &SyncCheckpoint{Cursor: encodeRDBMSCursor("products", "id", anchor), SourceID: anchor},
	})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 || batch.Documents[0].SourceID != "mysql:mydb:3" {
		t.Fatalf("documents = %+v", batch.Documents)
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorOpenSyncResumeAnchorMissing verifies an anchor that is no
// longer present restarts the window via ErrSyncResumeInvalid.
func TestMySQLConnectorOpenSyncResumeAnchorMissing(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"query":     "SELECT * FROM products",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "A"),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{
		FromBeginning: true,
		Resume:        &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "id", "mysql:mydb:99"), SourceID: "mysql:mydb:99"},
	})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	_, err = session.NextBatch(context.Background())
	if !errors.Is(err, ErrSyncResumeInvalid) {
		t.Fatalf("NextBatch error = %v, want ErrSyncResumeInvalid", err)
	}
}

// TestMySQLConnectorOpenSyncResumeInvalid verifies invalid resume cursors are
// rejected at OpenSync.
func TestMySQLConnectorOpenSyncResumeInvalid(t *testing.T) {
	base := map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"query":     "SELECT * FROM products",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}
	withoutID := map[string]any{}
	for k, v := range base {
		if k != "id_column" {
			withoutID[k] = v
		}
	}
	changedID := map[string]any{}
	for k, v := range base {
		changedID[k] = v
	}
	changedID["id_column"] = "other_id"

	cases := []struct {
		name   string
		config map[string]any
		resume *SyncCheckpoint
	}{
		{name: "malformed cursor", config: base, resume: &SyncCheckpoint{Cursor: "not-json"}},
		{name: "ordering not available", config: withoutID, resume: &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "id", "mysql:mydb:1")}},
		{name: "query no longer exists", config: base, resume: &SyncCheckpoint{Cursor: encodeRDBMSCursor("orders", "id", "mysql:mydb:1")}},
		{name: "ordering column changed", config: changedID, resume: &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "id", "mysql:mydb:1")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connector := newFixtureMySQLConnector(t, tc.config, nil)
			session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true, Resume: tc.resume})
			if !errors.Is(err, ErrSyncResumeInvalid) {
				t.Fatalf("OpenSync error = %v, want ErrSyncResumeInvalid", err)
			}
			if session != nil {
				t.Fatalf("OpenSync returned a session on invalid resume")
			}
		})
	}
}

// TestMySQLConnectorOpenSyncOrderingFallback verifies a custom query without
// the configured ordering column falls back to the unordered query and stops
// checkpointing.
func TestMySQLConnectorOpenSyncOrderingFallback(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"query":     "SELECT * FROM products",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		ordered := "SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC"
		unordered := "SELECT * FROM (SELECT * FROM products) AS ragflow_src"
		mock.ExpectQuery(regexp.QuoteMeta(ordered)).WillReturnError(
			&mysql.MySQLError{Number: 1054, Message: "Unknown column 'id' in 'order clause'"},
		)
		mock.ExpectQuery(regexp.QuoteMeta(unordered)).WillReturnRows(
			sqlmock.NewRows([]string{"name"}).AddRow("Product"),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 {
		t.Fatalf("documents len = %d, want 1", len(batch.Documents))
	}
	if batch.Checkpoint != nil {
		t.Fatalf("checkpoint = %+v, want nil for unordered fallback", batch.Checkpoint)
	}
}

// TestMySQLConnectorOpenSyncResumeOrderingFallback verifies a resume into a
// query that lost its ordering column restarts the window.
func TestMySQLConnectorOpenSyncResumeOrderingFallback(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"query":     "SELECT * FROM products",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		ordered := "SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(ordered)).WillReturnError(
			&mysql.MySQLError{Number: 1054, Message: "Unknown column 'id' in 'order clause'"},
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{
		FromBeginning: true,
		Resume:        &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "id", "mysql:mydb:1"), SourceID: "mysql:mydb:1"},
	})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	_, err = session.NextBatch(context.Background())
	if !errors.Is(err, ErrSyncResumeInvalid) {
		t.Fatalf("NextBatch error = %v, want ErrSyncResumeInvalid", err)
	}
}

// TestMySQLConnectorOpenSyncCheckpointQueryName verifies the checkpoint query
// name is the query that produced the last document, even when a later query
// in the same batch yields no documents.
func TestMySQLConnectorOpenSyncCheckpointQueryName(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":      "127.0.0.1",
		"port":      3306,
		"database":  "mydb",
		"sync_mode": "row",
		"id_column": "id",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
			sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("products").AddRow("orders"),
		)
		// Tables run sorted (orders, products); orders holds the last document
		// and products is empty, so the checkpoint must still point at orders.
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM orders) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "A"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM products) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name"}),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 1 || batch.Documents[0].SourceID != "mysql:mydb:1" {
		t.Fatalf("documents = %+v", batch.Documents)
	}
	if batch.Checkpoint == nil {
		t.Fatalf("checkpoint is nil, want resume checkpoint")
	}
	cursor, err := parseRDBMSCursor(batch.Checkpoint.Cursor)
	if err != nil {
		t.Fatalf("parse cursor: %v", err)
	}
	if cursor.Query != "orders" {
		t.Fatalf("checkpoint query = %q, want %q", cursor.Query, "orders")
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorOpenSyncIncrementalResumeComposite verifies an incremental
// sync resumes by the deterministic timestamp-plus-id ordering, so rows sharing
// a timestamp still resume in id order.
func TestMySQLConnectorOpenSyncIncrementalResumeComposite(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":             "127.0.0.1",
		"port":             3306,
		"database":         "mydb",
		"sync_mode":        "row",
		"query":            "SELECT * FROM products",
		"id_column":        "id",
		"timestamp_column": "updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT * FROM (SELECT * FROM products) AS ragflow_src " +
			"WHERE ragflow_src.updated_at >= '2026-01-01 00:00:00' AND ragflow_src.updated_at <= '2026-01-02 00:00:00' " +
			"ORDER BY ragflow_src.updated_at ASC, ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"title", "id", "updated_at"}).
				AddRow("report", 1, mustTime(t, "2026-01-01T12:00:00Z")).
				AddRow("report", 2, mustTime(t, "2026-01-01T12:00:00Z")).
				AddRow("report", 3, mustTime(t, "2026-01-01T13:00:00Z")),
		)
	})

	start := mustTime(t, "2026-01-01T00:00:00Z")
	end := mustTime(t, "2026-01-02T00:00:00Z")
	anchor := "mysql:mydb:1"
	session, err := connector.OpenSync(t.Context(), SyncRequest{
		WindowStart: &start,
		WindowEnd:   end,
		Resume:      &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "updated_at,id", anchor), SourceID: anchor},
	})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	if len(batch.Documents) != 2 ||
		batch.Documents[0].SourceID != "mysql:mydb:2" ||
		batch.Documents[1].SourceID != "mysql:mydb:3" {
		t.Fatalf("documents = %+v", batch.Documents)
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

// TestMySQLConnectorOpenSyncIncrementalResumeRejectsSingleOrder verifies an
// incremental resume cursor that does not carry the full timestamp-plus-id
// ordering key is rejected.
func TestMySQLConnectorOpenSyncIncrementalResumeRejectsSingleOrder(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":             "127.0.0.1",
		"port":             3306,
		"database":         "mydb",
		"sync_mode":        "row",
		"query":            "SELECT * FROM products",
		"id_column":        "id",
		"timestamp_column": "updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, nil)

	start := mustTime(t, "2026-01-01T00:00:00Z")
	end := mustTime(t, "2026-01-02T00:00:00Z")
	session, err := connector.OpenSync(t.Context(), SyncRequest{
		WindowStart: &start,
		WindowEnd:   end,
		Resume:      &SyncCheckpoint{Cursor: encodeRDBMSCursor("", "updated_at", "mysql:mydb:1"), SourceID: "mysql:mydb:1"},
	})
	if !errors.Is(err, ErrSyncResumeInvalid) {
		t.Fatalf("OpenSync error = %v, want ErrSyncResumeInvalid", err)
	}
	if session != nil {
		t.Fatalf("OpenSync returned a session on invalid resume")
	}
}

func readXLSXRows(t *testing.T, blob []byte, sheetName string) [][]string {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatalf("excelize.OpenReader failed: %v", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) != 1 || sheets[0] != sheetName {
		t.Fatalf("sheets = %v, want [%s]", sheets, sheetName)
	}
	rows, err := f.GetRows(sheetName)
	if err != nil {
		t.Fatalf("GetRows(%q) failed: %v", sheetName, err)
	}
	return rows
}

func collectAllSyncDocs(t *testing.T, session SyncSession) ([]SourceDocument, []*SyncCheckpoint) {
	t.Helper()
	var docs []SourceDocument
	var checkpoints []*SyncCheckpoint
	for {
		batch, err := session.NextBatch(context.Background())
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("NextBatch failed: %v", err)
		}
		docs = append(docs, batch.Documents...)
		checkpoints = append(checkpoints, batch.Checkpoint)
	}
	return docs, checkpoints
}

func TestMySQLConnectorDefaultTableXLSXMode(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":     "127.0.0.1",
		"port":     3306,
		"database": "mydb",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
			sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("products").AddRow("empty_tbl").AddRow("orders"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM empty_tbl")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "note"}),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "customer_name", "amount"}).
				AddRow(10, "Alice", "99.50").
				AddRow(11, "Bob", "12.00"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM products")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "sku"}).AddRow(1, "SKU-001"),
		)
	})

	if connector.syncMode != mysqlSyncModeTableXLSX {
		t.Fatalf("default syncMode = %q, want %q", connector.syncMode, mysqlSyncModeTableXLSX)
	}
	if connector.maxRowsPerFile != defaultMySQLMaxRowsPerFile {
		t.Fatalf("default maxRowsPerFile = %d, want %d", connector.maxRowsPerFile, defaultMySQLMaxRowsPerFile)
	}

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	defer session.Close()

	docs, checkpoints := collectAllSyncDocs(t, session)
	if len(docs) != 2 {
		t.Fatalf("docs len = %d, want 2 (empty table skipped)", len(docs))
	}
	if docs[0].SourceID != "mysql:mydb:table:orders" || docs[0].SemanticIdentifier != "orders" || docs[0].Extension != ".xlsx" {
		t.Fatalf("doc[0] identity = %q / %q / %q", docs[0].SourceID, docs[0].SemanticIdentifier, docs[0].Extension)
	}
	if docs[1].SourceID != "mysql:mydb:table:products" || docs[1].SemanticIdentifier != "products" || docs[1].Extension != ".xlsx" {
		t.Fatalf("doc[1] identity = %q / %q / %q", docs[1].SourceID, docs[1].SemanticIdentifier, docs[1].Extension)
	}
	if checkpoints[0] != nil {
		t.Fatalf("checkpoint[0] = %+v, want nil without id_column when splitting is enabled", checkpoints[0])
	}
	ordersRows := readXLSXRows(t, docs[0].Blob, "orders")
	if len(ordersRows) != 3 ||
		strings.Join(ordersRows[0], ",") != "id,customer_name,amount" ||
		strings.Join(ordersRows[1], ",") != "10,Alice,99.50" ||
		strings.Join(ordersRows[2], ",") != "11,Bob,12.00" {
		t.Fatalf("orders rows = %#v", ordersRows)
	}
	productRows := readXLSXRows(t, docs[1].Blob, "products")
	if len(productRows) != 2 ||
		strings.Join(productRows[0], ",") != "id,sku" ||
		strings.Join(productRows[1], ",") != "1,SKU-001" {
		t.Fatalf("product rows = %#v", productRows)
	}
	if docs[0].Metadata["table"] != "orders" ||
		docs[0].Metadata["row_count"] != "2" ||
		docs[0].Metadata["database"] != "mydb" ||
		docs[0].Metadata["column_count"] != "3" ||
		docs[0].Metadata["columns"] != "id, customer_name, amount" {
		t.Fatalf("metadata = %#v", docs[0].Metadata)
	}
}

func TestMySQLConnectorTableXLSXCustomQueryAndColumns(t *testing.T) {
	ts := mustTime(t, "2026-05-06T07:08:09Z")
	bigID := int64(9007199254740993)
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":            "127.0.0.1",
		"port":            3306,
		"database":        "mydb",
		"query":           "SELECT id, title, note, raw_bytes, updated_at FROM items",
		"content_columns": "id,title,note,raw_bytes,updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT id, title, note, raw_bytes, updated_at FROM items")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "title", "note", "raw_bytes", "updated_at"}).
				AddRow(bigID, "clean\x00title", nil, []byte("bytes-val"), ts),
		)
	})

	session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	defer session.Close()

	docs, _ := collectAllSyncDocs(t, session)
	if len(docs) != 1 {
		t.Fatalf("docs len = %d, want 1", len(docs))
	}
	doc := docs[0]
	if doc.SourceID != "mysql:mydb:query" || doc.SemanticIdentifier != "mydb_query" || doc.Extension != ".xlsx" {
		t.Fatalf("doc identity = %q / %q / %q", doc.SourceID, doc.SemanticIdentifier, doc.Extension)
	}
	rows := readXLSXRows(t, doc.Blob, "Sheet1")
	if len(rows) != 2 {
		t.Fatalf("rows len = %d, want 2", len(rows))
	}
	if strings.Join(rows[0], ",") != "id,title,note,raw_bytes,updated_at" {
		t.Fatalf("header = %#v", rows[0])
	}
	if rows[1][0] != "9007199254740993" || rows[1][1] != "cleantitle" || rows[1][2] != "" || rows[1][3] != "bytes-val" || rows[1][4] != "2026-05-06 07:08:09" {
		t.Fatalf("row = %#v", rows[1])
	}
}

func TestMySQLConnectorTableXLSXStableFingerprint(t *testing.T) {
	run := func(val string) string {
		connector := newFixtureMySQLConnector(t, map[string]any{
			"host":     "127.0.0.1",
			"port":     3306,
			"database": "mydb",
			"query":    "SELECT id, name FROM orders",
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SELECT id, name FROM orders")).WillReturnRows(
				sqlmock.NewRows([]string{"id", "name"}).AddRow(1, val),
			)
		})
		session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
		if err != nil {
			t.Fatalf("OpenSync failed: %v", err)
		}
		defer session.Close()
		docs, _ := collectAllSyncDocs(t, session)
		if len(docs) != 1 {
			t.Fatalf("docs len = %d, want 1", len(docs))
		}
		return docs[0].Fingerprint
	}

	fp1 := run("Alice")
	fp2 := run("Alice")
	fp3 := run("Bob")
	if fp1 == "" || len(fp1) != 32 || fp1 != fp2 {
		t.Fatalf("expected identical 32-char fingerprints, got %q (len=%d) and %q", fp1, len(fp1), fp2)
	}
	if fp1 == fp3 {
		t.Fatalf("expected different fingerprint when data changes, both %q", fp1)
	}
}

func TestMySQLConnectorTableXLSXMaxRowsSplit(t *testing.T) {
	t.Run("5 rows split by 2", func(t *testing.T) {
		connector := newFixtureMySQLConnector(t, map[string]any{
			"host":              "127.0.0.1",
			"port":              3306,
			"database":          "mydb",
			"id_column":         "id",
			"max_rows_per_file": 2,
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("orders"),
			)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM orders) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
				sqlmock.NewRows([]string{"id", "name"}).
					AddRow(1, "A").AddRow(2, "B").AddRow(3, "C").AddRow(4, "D").AddRow(5, "E"),
			)
		})
		session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
		if err != nil {
			t.Fatalf("OpenSync failed: %v", err)
		}
		defer session.Close()
		docs, checkpoints := collectAllSyncDocs(t, session)
		if len(docs) != 3 {
			t.Fatalf("docs len = %d, want 3", len(docs))
		}
		wantIDs := []string{
			"mysql:mydb:table:orders:part:1",
			"mysql:mydb:table:orders:part:2",
			"mysql:mydb:table:orders:part:3",
		}
		wantNames := []string{"orders_part_001", "orders_part_002", "orders_part_003"}
		wantCounts := []int{3, 3, 2}
		for i, doc := range docs {
			if doc.SourceID != wantIDs[i] || doc.SemanticIdentifier != wantNames[i] {
				t.Fatalf("doc[%d] = %q / %q", i, doc.SourceID, doc.SemanticIdentifier)
			}
			if checkpoints[i] == nil || checkpoints[i].SourceID != wantIDs[i] {
				t.Fatalf("checkpoint[%d] = %+v", i, checkpoints[i])
			}
			rows := readXLSXRows(t, doc.Blob, "orders")
			if len(rows) != wantCounts[i] {
				t.Fatalf("doc[%d] rows len = %d, want %d", i, len(rows), wantCounts[i])
			}
		}
	})

	t.Run("2 rows exact boundary stays single file", func(t *testing.T) {
		connector := newFixtureMySQLConnector(t, map[string]any{
			"host":              "127.0.0.1",
			"port":              3306,
			"database":          "mydb",
			"id_column":         "id",
			"max_rows_per_file": 2,
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("orders"),
			)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM orders) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
				sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "A").AddRow(2, "B"),
			)
		})
		session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
		if err != nil {
			t.Fatalf("OpenSync failed: %v", err)
		}
		defer session.Close()
		docs, _ := collectAllSyncDocs(t, session)
		if len(docs) != 1 || docs[0].SourceID != "mysql:mydb:table:orders" || docs[0].SemanticIdentifier != "orders" {
			t.Fatalf("docs = %+v", docs)
		}
	})

	t.Run("max_rows_per_file 0 disables splitting", func(t *testing.T) {
		connector := newFixtureMySQLConnector(t, map[string]any{
			"host":              "127.0.0.1",
			"port":              3306,
			"database":          "mydb",
			"id_column":         "id",
			"max_rows_per_file": 0,
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("orders"),
			)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM orders) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
				sqlmock.NewRows([]string{"id", "name"}).
					AddRow(1, "A").AddRow(2, "B").AddRow(3, "C").AddRow(4, "D").AddRow(5, "E"),
			)
		})
		session, err := connector.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
		if err != nil {
			t.Fatalf("OpenSync failed: %v", err)
		}
		defer session.Close()
		docs, _ := collectAllSyncDocs(t, session)
		if len(docs) != 1 || docs[0].SourceID != "mysql:mydb:table:orders" {
			t.Fatalf("docs = %+v", docs)
		}
		if rows := readXLSXRows(t, docs[0].Blob, "orders"); len(rows) != 6 {
			t.Fatalf("rows len = %d, want 6", len(rows))
		}
	})
}

func TestMySQLConnectorTableXLSXIncrementalSnapshot(t *testing.T) {
	t1 := mustTime(t, "2026-01-01T10:00:00Z")
	t2 := mustTime(t, "2026-01-03T15:30:00Z")
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":             "127.0.0.1",
		"port":             3306,
		"database":         "mydb",
		"query":            "SELECT id, updated_at FROM orders",
		"id_column":        "id",
		"timestamp_column": "updated_at",
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		expected := "SELECT * FROM (SELECT id, updated_at FROM orders) AS ragflow_src ORDER BY ragflow_src.id ASC"
		mock.ExpectQuery(regexp.QuoteMeta(expected)).WillReturnRows(
			sqlmock.NewRows([]string{"id", "updated_at"}).AddRow(1, t1).AddRow(2, t2),
		)
	})

	start := mustTime(t, "2026-01-02T00:00:00Z")
	end := mustTime(t, "2026-01-04T00:00:00Z")
	session, err := connector.OpenSync(t.Context(), SyncRequest{WindowStart: &start, WindowEnd: end})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	defer session.Close()

	docs, _ := collectAllSyncDocs(t, session)
	if len(docs) != 1 {
		t.Fatalf("docs len = %d, want 1", len(docs))
	}
	if !docs[0].UpdatedAt.Equal(t2) {
		t.Fatalf("UpdatedAt = %s, want %s", docs[0].UpdatedAt, t2)
	}
	if rows := readXLSXRows(t, docs[0].Blob, "Sheet1"); len(rows) != 3 {
		t.Fatalf("rows len = %d, want 3 (full table snapshot)", len(rows))
	}
}

func TestMySQLConnectorTableXLSXPrune(t *testing.T) {
	connector := newFixtureMySQLConnector(t, map[string]any{
		"host":              "127.0.0.1",
		"port":              3306,
		"database":          "mydb",
		"max_rows_per_file": 2,
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
			sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("empty_tbl").AddRow("small_tbl").AddRow("big_tbl"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM (SELECT * FROM big_tbl) AS ragflow_src")).WillReturnRows(
			sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(5),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM (SELECT * FROM empty_tbl) AS ragflow_src")).WillReturnRows(
			sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(0),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM (SELECT * FROM small_tbl) AS ragflow_src")).WillReturnRows(
			sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(2),
		)
	})

	session, err := connector.OpenPrune(t.Context(), PruneRequest{})
	if err != nil {
		t.Fatalf("OpenPrune failed: %v", err)
	}
	defer session.Close()

	batch, err := session.NextBatch(context.Background())
	if err != nil {
		t.Fatalf("NextBatch failed: %v", err)
	}
	got := make([]string, len(batch.Documents))
	for i, d := range batch.Documents {
		got[i] = d.SourceID
	}
	want := []string{
		"mysql:mydb:table:big_tbl:part:1",
		"mysql:mydb:table:big_tbl:part:2",
		"mysql:mydb:table:big_tbl:part:3",
		"mysql:mydb:table:small_tbl",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("prune ids = %v, want %v", got, want)
	}
	if _, err = session.NextBatch(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("NextBatch EOF = %v", err)
	}
}

func TestMySQLConnectorValidateSyncModeAndMaxRows(t *testing.T) {
	t.Run("invalid sync_mode", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":      "127.0.0.1",
			"port":      3306,
			"database":  "mydb",
			"sync_mode": "csv",
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, nil)
		if err := c.Validate(context.Background()); err == nil || !strings.Contains(err.Error(), "sync_mode") {
			t.Fatalf("Validate error = %v, want sync_mode error", err)
		}
	})

	t.Run("negative max_rows_per_file", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":              "127.0.0.1",
			"port":              3306,
			"database":          "mydb",
			"max_rows_per_file": -1,
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, nil)
		if err := c.Validate(context.Background()); err == nil || !strings.Contains(err.Error(), "max_rows_per_file") {
			t.Fatalf("Validate error = %v, want max_rows_per_file error", err)
		}
	})

	t.Run("non-integer max_rows_per_file", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":              "127.0.0.1",
			"port":              3306,
			"database":          "mydb",
			"max_rows_per_file": "abc",
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, nil)
		if err := c.Validate(context.Background()); err == nil || !strings.Contains(err.Error(), "max_rows_per_file") {
			t.Fatalf("Validate error = %v, want max_rows_per_file error", err)
		}
	})

	t.Run("max_rows_per_file 0 passes", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":              "127.0.0.1",
			"port":              3306,
			"database":          "mydb",
			"max_rows_per_file": 0,
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectPing()
		})
		if err := c.Validate(context.Background()); err != nil {
			t.Fatalf("Validate failed: %v", err)
		}
	})
}

func TestMySQLConnectorListTables(t *testing.T) {
	t.Run("sorted table list", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, nil, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("whitelist").AddRow("alarm_result").AddRow("device"),
			)
		})
		tables, err := c.ListTables(context.Background())
		if err != nil {
			t.Fatalf("ListTables failed: %v", err)
		}
		if strings.Join(tables, ",") != "alarm_result,device,whitelist" {
			t.Fatalf("tables = %v, want [alarm_result device whitelist]", tables)
		}
	})

	t.Run("empty database returns non-nil empty slice", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, nil, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}),
			)
		})
		tables, err := c.ListTables(context.Background())
		if err != nil {
			t.Fatalf("ListTables failed: %v", err)
		}
		if tables == nil || len(tables) != 0 {
			t.Fatalf("tables = %#v, want non-nil empty slice", tables)
		}
	})

	t.Run("missing credentials or host rejected", func(t *testing.T) {
		cases := []map[string]any{
			{"port": 3306, "database": "mydb", "credentials": map[string]any{"username": "root"}},
			{"host": "127.0.0.1", "port": 3306, "credentials": map[string]any{"username": "root"}},
			{"host": "127.0.0.1", "port": 3306, "database": "mydb", "credentials": map[string]any{}},
		}
		for _, cfg := range cases {
			c := newFixtureMySQLConnector(t, cfg, nil)
			if _, err := c.ListTables(context.Background()); err == nil {
				t.Fatalf("ListTables(%v) expected error, got nil", cfg)
			}
		}
	})
}

func TestMySQLConnectorTablesFilterTableXLSX(t *testing.T) {
	c := newFixtureMySQLConnector(t, map[string]any{
		"host":     "127.0.0.1",
		"port":     3306,
		"database": "mydb",
		"tables":   []any{"orders", "missing_tbl", "orders"},
		"credentials": map[string]any{
			"username": "root",
			"password": "secret",
		},
	}, func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
			sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("products").AddRow("orders").AddRow("audit"),
		)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders")).WillReturnRows(
			sqlmock.NewRows([]string{"id", "amount"}).AddRow(1, "42.00"),
		)
	})

	session, err := c.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
	if err != nil {
		t.Fatalf("OpenSync failed: %v", err)
	}
	defer session.Close()

	docs, _ := collectAllSyncDocs(t, session)
	if len(docs) != 1 || docs[0].SourceID != "mysql:mydb:table:orders" || docs[0].SemanticIdentifier != "orders" {
		t.Fatalf("docs = %+v, want single orders.xlsx", docs)
	}
}

func TestMySQLConnectorTablesFilterRowModeAndPrune(t *testing.T) {
	t.Run("row mode sync filters tables", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":      "127.0.0.1",
			"port":      3306,
			"database":  "mydb",
			"sync_mode": "row",
			"id_column": "id",
			"tables":    []any{"device"},
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("alarm_result").AddRow("device"),
			)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM (SELECT * FROM device) AS ragflow_src ORDER BY ragflow_src.id ASC")).WillReturnRows(
				sqlmock.NewRows([]string{"id", "name"}).AddRow(7, "Router"),
			)
		})
		session, err := c.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
		if err != nil {
			t.Fatalf("OpenSync failed: %v", err)
		}
		defer session.Close()
		docs, _ := collectAllSyncDocs(t, session)
		if len(docs) != 1 || docs[0].SourceID != "mysql:mydb:7" {
			t.Fatalf("docs = %+v, want single row from device", docs)
		}
	})

	t.Run("table_xlsx prune filters tables", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":     "127.0.0.1",
			"port":     3306,
			"database": "mydb",
			"tables":   []string{"alarm_result"},
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES")).WillReturnRows(
				sqlmock.NewRows([]string{"Tables_in_mydb"}).AddRow("alarm_result").AddRow("device"),
			)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM (SELECT * FROM alarm_result) AS ragflow_src")).WillReturnRows(
				sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(3),
			)
		})
		session, err := c.OpenPrune(t.Context(), PruneRequest{})
		if err != nil {
			t.Fatalf("OpenPrune failed: %v", err)
		}
		defer session.Close()
		batch, err := session.NextBatch(context.Background())
		if err != nil {
			t.Fatalf("NextBatch failed: %v", err)
		}
		if len(batch.Documents) != 1 || batch.Documents[0].SourceID != "mysql:mydb:table:alarm_result" {
			t.Fatalf("prune docs = %+v", batch.Documents)
		}
	})

	t.Run("custom query overrides tables", func(t *testing.T) {
		c := newFixtureMySQLConnector(t, map[string]any{
			"host":     "127.0.0.1",
			"port":     3306,
			"database": "mydb",
			"tables":   []string{"device"},
			"query":    "SELECT id, title FROM custom_view",
			"credentials": map[string]any{
				"username": "root",
				"password": "secret",
			},
		}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(regexp.QuoteMeta("SELECT id, title FROM custom_view")).WillReturnRows(
				sqlmock.NewRows([]string{"id", "title"}).AddRow(1, "Custom"),
			)
		})
		session, err := c.OpenSync(t.Context(), SyncRequest{FromBeginning: true})
		if err != nil {
			t.Fatalf("OpenSync failed: %v", err)
		}
		defer session.Close()
		docs, _ := collectAllSyncDocs(t, session)
		if len(docs) != 1 || docs[0].SourceID != "mysql:mydb:query" {
			t.Fatalf("docs = %+v, want mysql:mydb:query", docs)
		}
	})
}
