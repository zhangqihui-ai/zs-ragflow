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
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-sql-driver/mysql"
	"github.com/xuri/excelize/v2"
)

const (
	defaultMySQLBatchSize      = 32
	defaultMySQLMaxRowsPerFile = 5000
	mysqlSyncModeTableXLSX     = "table_xlsx"
	mysqlSyncModeRow           = "row"
)

// MySQLConnector imports MySQL data as documents.
//
// By default (sync_mode "table_xlsx"), each table (or custom SQL query result)
// is exported as one or more .xlsx documents using raw column names as headers,
// automatically split when exceeding max_rows_per_file (default 5000, 0 disables
// splitting). Setting sync_mode to "row" preserves the legacy per-row document
// export mode.
type MySQLConnector struct {
	outputPolicy
	host            string
	port            int
	database        string
	query           string
	contentColumns  []string
	metadataColumns []string
	idColumn        string
	timestampColumn string
	fileExtension   string
	batchSize       int
	syncMode        string
	maxRowsPerFile  int
	syncModeInvalid bool
	maxRowsInvalid  bool
	username        string
	password        string

	openDB func(dsn string) (*sql.DB, error)
}

// NewMySQLConnector creates a MySQL connector from connector config.
func NewMySQLConnector(config map[string]any) (*MySQLConnector, error) {
	credentials, _ := config["credentials"].(map[string]any)
	syncMode, syncModeInvalid := parseMySQLSyncMode(config["sync_mode"])
	maxRowsPerFile, maxRowsValid := parseNonNegativeConfigInt(config["max_rows_per_file"], defaultMySQLMaxRowsPerFile)
	connector := &MySQLConnector{
		outputPolicy:    databasePolicy(config),
		host:            strings.TrimSpace(stringConfig(config["host"])),
		port:            configInt(config["port"], 3306),
		database:        strings.TrimSpace(stringConfig(config["database"])),
		idColumn:        strings.TrimSpace(stringConfig(config["id_column"])),
		timestampColumn: strings.TrimSpace(stringConfig(config["timestamp_column"])),
		fileExtension:   fileExtensionFromConfig(config["file_extension"]),
		batchSize:       configInt(config["batch_size"], defaultMySQLBatchSize),
		syncMode:        syncMode,
		maxRowsPerFile:  maxRowsPerFile,
		syncModeInvalid: syncModeInvalid,
		maxRowsInvalid:  !maxRowsValid,
		username:        strings.TrimSpace(stringConfig(credentials["username"])),
		password:        stringConfig(credentials["password"]),
	}
	// Production dials through the SSRF-guarded, DNS-pinned openDB. Tests
	// replace it with an injected openDB that avoids the real network.
	connector.openDB = func(dsn string) (*sql.DB, error) {
		return connector.openPinned(dsn)
	}
	connector.query = connector.sanitizeQuery(stringConfig(config["query"]))

	connector.contentColumns = connector.splitColumns(config["content_columns"])
	connector.metadataColumns = connector.splitColumns(config["metadata_columns"])
	return connector, nil
}

func parseMySQLSyncMode(value any) (string, bool) {
	raw := strings.ToLower(strings.TrimSpace(stringConfig(value)))
	switch raw {
	case "", mysqlSyncModeTableXLSX:
		return mysqlSyncModeTableXLSX, false
	case mysqlSyncModeRow:
		return mysqlSyncModeRow, false
	default:
		return raw, true
	}
}

func parseNonNegativeConfigInt(value any, fallback int) (int, bool) {
	if value == nil {
		return fallback, true
	}
	switch typed := value.(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return fallback, true
		}
		parsed, err := strconv.Atoi(trimmed)
		if err != nil || parsed < 0 {
			return 0, false
		}
		return parsed, true
	case int:
		if typed < 0 {
			return 0, false
		}
		return typed, true
	case int64:
		if typed < 0 {
			return 0, false
		}
		return int(typed), true
	case float64:
		if typed < 0 || typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	default:
		return 0, false
	}
}

func (c *MySQLConnector) isTableXLSXMode() bool {
	return c.syncMode != mysqlSyncModeRow
}

// Validate validates MySQL connector settings and credentials.
func (c *MySQLConnector) Validate(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("mysql connector is nil")
	}
	if c.username == "" {
		return fmt.Errorf("RDBMS (mysql): missing username")
	}
	if c.host == "" {
		return fmt.Errorf("Database host is required")
	}
	if c.database == "" {
		return fmt.Errorf("Database name is required")
	}
	if c.batchSize <= 0 {
		return fmt.Errorf("batch_size must be a positive integer")
	}
	if c.syncModeInvalid {
		return fmt.Errorf("sync_mode must be %q or %q", mysqlSyncModeTableXLSX, mysqlSyncModeRow)
	}
	if c.maxRowsInvalid {
		return fmt.Errorf("max_rows_per_file must be a non-negative integer")
	}
	db, err := c.open()
	if err != nil {
		return fmt.Errorf("Failed to connect to MySQL: %w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("Failed to connect to MySQL: %w", err)
	}
	return nil
}

// ValidateConnectorSetting validates MySQL settings from an unsaved config.
func (c *MySQLConnector) ValidateConnectorSetting(ctx context.Context, request map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, connectorSettingValidationTimeout)
	defer cancel()
	return c.Validate(ctx)
}

// ListTables returns sorted table names from the configured MySQL database.
func (c *MySQLConnector) ListTables(ctx context.Context) ([]string, error) {
	if c == nil {
		return nil, fmt.Errorf("mysql connector is nil")
	}
	if c.username == "" {
		return nil, fmt.Errorf("RDBMS (mysql): missing username")
	}
	if c.host == "" {
		return nil, fmt.Errorf("Database host is required")
	}
	if c.database == "" {
		return nil, fmt.Errorf("Database name is required")
	}
	ctx, cancel := context.WithTimeout(ctx, connectorSettingValidationTimeout)
	defer cancel()
	db, err := c.open()
	if err != nil {
		return nil, fmt.Errorf("Failed to connect to MySQL: %w", err)
	}
	defer db.Close()
	return listMySQLTables(ctx, db)
}

func listMySQLTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SHOW TABLES")
	if err != nil {
		return nil, fmt.Errorf("Failed to list MySQL tables: %w", err)
	}
	defer rows.Close()
	tables := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("Failed to read MySQL table name: %w", err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("Failed to list MySQL tables: %w", err)
	}
	sort.Strings(tables)
	return tables, nil
}

var simpleMySQLIdentRE = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func quoteMySQLTable(table string) string {
	if simpleMySQLIdentRE.MatchString(table) {
		return table
	}
	return "`" + strings.ReplaceAll(table, "`", "``") + "`"
}

// OpenSync opens one MySQL sync session.
func (c *MySQLConnector) OpenSync(ctx context.Context, request SyncRequest) (SyncSession, error) {
	if c.isTableXLSXMode() {
		return c.openTableXLSXSync(ctx, request)
	}
	db, err := c.open()
	if err != nil {
		return nil, err
	}
	bases, err := c.baseQueries(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	queries := c.buildSyncQueries(bases, request)
	orderColumn := c.syncOrderColumn(request)
	session := &mysqlSyncSession{
		connector:         c,
		db:                db,
		batchSize:         c.batchSize,
		orderColumn:       orderColumn,
		checkpointEnabled: orderColumn != "",
		lastDocQuery:      -1,
	}
	for _, q := range queries {
		session.queries = append(session.queries, q.sql)
		session.queryNames = append(session.queryNames, q.name)
		session.orderedFlags = append(session.orderedFlags, q.ordered)
		session.fallbackQueries = append(session.fallbackQueries, q.fallback)
	}
	if err := session.applyResume(request.Resume); err != nil {
		db.Close()
		return nil, err
	}
	return session, nil
}

// OpenPrune opens one complete MySQL prune snapshot session.
func (c *MySQLConnector) OpenPrune(ctx context.Context, request PruneRequest) (PruneSession, error) {
	if c.isTableXLSXMode() {
		return c.openTableXLSXPrune(ctx, request)
	}
	db, err := c.open()
	if err != nil {
		return nil, err
	}
	bases, err := c.baseQueries(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	queries := make([]string, 0, len(bases))
	for _, base := range bases {
		queries = append(queries, c.buildSlimQuery(base.sql))
	}
	return &mysqlPruneSession{bases: bases, connector: c, db: db, queries: queries, batchSize: c.batchSize}, nil
}

// open builds a MySQL connection with Python-compatible settings. The default
// openDB (wired in NewMySQLConnector) validates the host against the shared
// SSRF guard and pins the dial; tests inject an openDB that bypasses the real
// network.
func (c *MySQLConnector) open() (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = c.username
	cfg.Passwd = c.password
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("%s:%d", c.host, c.port)
	cfg.DBName = c.database
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	return c.openDB(cfg.FormatDSN())
}

// openPinned is the production openDB: it validates the configured host with
// the shared host-type SSRF guard and routes the connection through a custom
// network whose dialer is pinned to the validated IP, closing the
// DNS-rebinding window between validation and the TCP connect. The DSN keeps
// the original hostname (TLS ServerName / host-based routing), while
// go-sql-driver resolves the custom network through mysql.RegisterDialContext.
func (c *MySQLConnector) openPinned(_ string) (*sql.DB, error) {
	pinIP, err := assertConnectorHostSafe(c.host)
	if err != nil {
		return nil, err
	}
	network := mysqlPinnedNetwork(c.host, c.port, pinIP)
	mysql.RegisterDialContext(network, mysqlPinnedDial(pinIP, c.port))
	cfg := mysql.NewConfig()
	cfg.User = c.username
	cfg.Passwd = c.password
	cfg.Net = network
	cfg.Addr = net.JoinHostPort(c.host, strconv.Itoa(c.port))
	cfg.DBName = c.database
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	return sql.Open("mysql", cfg.FormatDSN())
}

// mysqlPinnedNetwork returns a deterministic custom network name for a
// host/port/IP pin. Each distinct pin gets its own registered network, so a DNS
// change can never make one connector reuse another connector's dialer. The
// name is hex-only so it round-trips through go-sql-driver's DSN parser.
func mysqlPinnedNetwork(host string, port int, pinIP net.IP) string {
	sum := md5.Sum([]byte(fmt.Sprintf("%s:%d:%s", host, port, pinIP.String())))
	return "pinned-" + hex.EncodeToString(sum[:8])
}

// mysqlPinnedDial returns a go-sql-driver dialer that connects every dial on
// its registered network to pinIP:port, ignoring the host the driver parsed
// from the DSN.
func mysqlPinnedDial(pinIP net.IP, port int) mysql.DialContextFunc {
	return func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(pinIP.String(), strconv.Itoa(port)))
	}
}

// baseQueries returns the configured query or a SELECT per table. When tables
// are explicitly configured, only matching tables returned by SHOW TABLES are
// included. Table names are sorted so the sync stream order is stable across
// runs and a resume cursor can reliably skip already-processed tables.
func (c *MySQLConnector) baseQueries(ctx context.Context, db *sql.DB) ([]rdbmsQuery, error) {
	if c.query != "" {
		return []rdbmsQuery{{name: "", sql: c.query}}, nil
	}
	tables, err := listMySQLTables(ctx, db)
	if err != nil {
		return nil, err
	}
	queries := make([]rdbmsQuery, 0, len(tables))
	for _, table := range tables {
		if !c.includes(table) {
			continue
		}
		queries = append(queries, rdbmsQuery{name: table, sql: fmt.Sprintf("SELECT * FROM %s", quoteMySQLTable(table))})
	}
	return queries, nil
}

// buildSyncQueries applies the incremental window and a stable ordering when
// one is available, so a checkpoint can resume the stream from an anchor.
// Each query carries an unordered fallback used when a custom SQL query does
// not expose the configured ordering column.
func (c *MySQLConnector) buildSyncQueries(bases []rdbmsQuery, request SyncRequest) []rdbmsSyncQuery {
	queries := make([]rdbmsSyncQuery, 0, len(bases))
	switch {
	case !request.FromBeginning && c.timestampColumn != "":
		start := request.WindowStart
		end := &request.WindowEnd
		for _, base := range bases {
			queries = append(queries, rdbmsSyncQuery{
				name:     base.name,
				sql:      c.buildTimeFilteredOrderedQuery(base.sql, start, end),
				ordered:  true,
				fallback: c.buildTimeFilteredQuery(base.sql, start, end),
			})
		}
	case request.FromBeginning && c.idColumn != "":
		for _, base := range bases {
			queries = append(queries, rdbmsSyncQuery{
				name:     base.name,
				sql:      c.buildOrderedQuery(base.sql, c.idColumn),
				ordered:  true,
				fallback: c.wrapQuery(base.sql),
			})
		}
	default:
		for _, base := range bases {
			queries = append(queries, rdbmsSyncQuery{name: base.name, sql: base.sql})
		}
	}
	return queries
}

// syncOrderColumn returns the ordering key that makes this sync window
// deterministic, or "" when the connector cannot checkpoint/resume the
// stream (no stable ordering key). Incremental windows order by timestamp
// plus id so rows sharing a timestamp still resume deterministically.
func (c *MySQLConnector) syncOrderColumn(request SyncRequest) string {
	switch {
	case !request.FromBeginning && c.timestampColumn != "" && c.idColumn != "":
		return c.timestampColumn + "," + c.idColumn
	case request.FromBeginning && c.idColumn != "":
		return c.idColumn
	}
	return ""
}

// buildOrderedQuery wraps the base query and orders it by a stable column so
// connector sync can resume from a checkpoint.
func (c *MySQLConnector) buildOrderedQuery(base, orderColumn string) string {
	return c.wrapQuery(base) + " ORDER BY ragflow_src." + orderColumn + " ASC"
}

// buildTimeFilteredQuery wraps the base query and appends timestamp bounds.
func (c *MySQLConnector) buildTimeFilteredQuery(base string, start, end *time.Time) string {
	conditions := []string{}
	if start != nil {
		conditions = append(conditions, fmt.Sprintf("ragflow_src.%s >= %s", c.timestampColumn, c.formatDatetime(*start)))
	}
	if end != nil {
		conditions = append(conditions, fmt.Sprintf("ragflow_src.%s <= %s", c.timestampColumn, c.formatDatetime(*end)))
	}
	query := c.wrapQuery(base)
	if len(conditions) > 0 {
		query = query + " WHERE " + strings.Join(conditions, " AND ")
	}
	return query
}

// buildTimeFilteredOrderedQuery is the incremental query plus a deterministic
// ORDER BY on the timestamp and id columns, which resume relies on. Without a
// configured id column the order is timestamp-only and the stream is not
// checkpointed.
func (c *MySQLConnector) buildTimeFilteredOrderedQuery(base string, start, end *time.Time) string {
	query := c.buildTimeFilteredQuery(base, start, end) + " ORDER BY ragflow_src." + c.timestampColumn + " ASC"
	if c.idColumn != "" {
		query += ", ragflow_src." + c.idColumn + " ASC"
	}
	return query
}

// buildSlimQuery selects only the columns needed to identify documents.
func (c *MySQLConnector) buildSlimQuery(base string) string {
	columns := []string{}
	if c.idColumn != "" {
		columns = []string{c.idColumn}
	} else {
		columns = c.contentColumns
	}
	if len(columns) == 0 {
		return c.wrapQuery(base)
	}
	selects := make([]string, 0, len(columns))
	for _, column := range columns {
		selects = append(selects, fmt.Sprintf("ragflow_src.%s", column))
	}
	return fmt.Sprintf("SELECT %s FROM (%s) AS ragflow_src", strings.Join(selects, ", "), c.stripOrderBy(base))
}

// wrapQuery wraps the base query as a derived table named ragflow_src.
func (c *MySQLConnector) wrapQuery(base string) string {
	return fmt.Sprintf("SELECT * FROM (%s) AS ragflow_src", c.stripOrderBy(base))
}

// stripOrderBy removes a trailing top-level ORDER BY clause.
func (c *MySQLConnector) stripOrderBy(query string) string {
	pattern := regexp.MustCompile(`(?i)\border\s+by\b`)
	cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	matches := pattern.FindAllStringIndex(cleaned, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		prefix := cleaned[:matches[i][0]]
		if strings.Count(prefix, "(") == strings.Count(prefix, ")") {
			return strings.TrimSpace(prefix)
		}
	}
	return cleaned
}

// formatDatetime renders a UTC time as a MySQL datetime literal.
func (c *MySQLConnector) formatDatetime(value time.Time) string {
	return "'" + value.UTC().Format("2006-01-02 15:04:05") + "'"
}

// scanRow scans the current row into an ordered column map.
func (c *MySQLConnector) scanRow(rows *sql.Rows) (map[string]any, []string, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	values := make([]any, len(columns))
	pointers := make([]any, len(columns))
	for i := range values {
		pointers[i] = &values[i]
	}
	if err := rows.Scan(pointers...); err != nil {
		return nil, nil, err
	}
	row := make(map[string]any, len(columns))
	for i, column := range columns {
		row[column] = c.normalizeValue(values[i])
	}
	return row, columns, nil
}

// normalizeValue converts driver byte slices to strings.
func (c *MySQLConnector) normalizeValue(value any) any {
	if bytes, ok := value.([]byte); ok {
		return string(bytes)
	}
	if _, ok := value.(time.Time); ok {
		return value
	}
	if valuer, ok := value.(driver.Valuer); ok {
		if converted, err := valuer.Value(); err == nil {
			return c.normalizeValue(converted)
		}
	}
	return value
}

// contentColumnsForRow resolves the content columns for a row, excluding the
// structural id and timestamp columns when no content columns are configured.
func (c *MySQLConnector) contentColumnsForRow(row map[string]any, orderedColumns []string) []string {
	if len(c.contentColumns) > 0 {
		return c.contentColumns
	}
	excluded := map[string]bool{}
	if c.idColumn != "" {
		excluded[c.idColumn] = true
	}
	if c.timestampColumn != "" {
		excluded[c.timestampColumn] = true
	}
	columns := make([]string, 0, len(orderedColumns))
	for _, column := range orderedColumns {
		if _, ok := row[column]; ok && !excluded[column] {
			columns = append(columns, column)
		}
	}
	return columns
}

// buildContent renders the document content from the resolved content columns.
func (c *MySQLConnector) buildContent(row map[string]any, columns []string) string {
	parts := []string{}
	for _, column := range columns {
		value, ok := row[column]
		if !ok || value == nil {
			continue
		}
		parts = append(parts, fmt.Sprintf("【%s】:\n%s", column, c.renderValue(value)))
	}
	return strings.Join(parts, "\n\n")
}

// buildDocumentID derives the stable document id, matching the Python format
// "mysql:<database>:<id value>" with an MD5 content fallback.
func (c *MySQLConnector) buildDocumentID(row map[string]any, orderedColumns []string) string {
	if c.idColumn != "" {
		if value, ok := row[c.idColumn]; ok && value != nil {
			return fmt.Sprintf("mysql:%s:%s", c.database, fmt.Sprint(value))
		}
	}
	content := c.buildContent(row, c.contentColumnsForRow(row, orderedColumns))
	sum := md5.Sum([]byte(content))
	return fmt.Sprintf("mysql:%s:%s", c.database, hex.EncodeToString(sum[:]))
}

// rowToSourceDocument converts a database row into the syncer model.
func (c *MySQLConnector) rowToSourceDocument(row map[string]any, orderedColumns []string) (SourceDocument, bool) {
	contentColumns := c.contentColumnsForRow(row, orderedColumns)
	content := c.buildContent(row, contentColumns)

	metadata := map[string]any{}
	for _, column := range c.metadataColumns {
		value, ok := row[column]
		if !ok || value == nil {
			continue
		}
		metadata[column] = c.formatMetadataValue(value)
	}

	updatedAt := time.Now().UTC()
	if c.timestampColumn != "" {
		if ts, ok := row[c.timestampColumn].(time.Time); ok {
			updatedAt = ts.UTC()
		}
	}

	semanticID := "database_record"
	if len(contentColumns) > 0 {
		if value, ok := row[contentColumns[0]]; ok && value != nil {
			semanticID = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(fmt.Sprint(value), "\n", " "), "\r", " "))
			if semanticID == "" {
				semanticID = "database_record"
			} else if len(semanticID) > 100 {
				semanticID = semanticID[:100]
			}
		}
	}

	sourceID := c.buildDocumentID(row, orderedColumns)
	blob := []byte(content)
	return SourceDocument{
		SourceID:           sourceID,
		SemanticIdentifier: semanticID,
		Extension:          c.fileExtension,
		Blob:               blob,
		UpdatedAt:          updatedAt,
		SizeBytes:          int64(len(blob)),
		Metadata:           metadata,
		Fingerprint: stableFingerprint(map[string]any{
			"id":       sourceID,
			"content":  content,
			"metadata": metadata,
		}),
	}, true
}

// renderValue formats a row value for document content.
func (c *MySQLConnector) renderValue(value any) string {
	if typed, ok := value.(time.Time); ok {
		return typed.Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(value)
}

// formatMetadataValue formats a row value for metadata, mirroring Python's
// isoformat for datetimes and string rendering otherwise.
func (c *MySQLConnector) formatMetadataValue(value any) string {
	if typed, ok := value.(time.Time); ok {
		return typed.Format(time.RFC3339)
	}
	return fmt.Sprint(value)
}

// sanitizeQuery tolerates queries pasted from a markdown code fence.
func (c *MySQLConnector) sanitizeQuery(raw string) string {
	fenceLanguages := map[string]bool{"sql": true, "tsql": true, "t-sql": true, "mssql": true, "mysql": true, "postgresql": true, "psql": true}
	query := strings.TrimSpace(raw)
	if query == "" {
		return ""
	}
	if strings.HasPrefix(query, "```") {
		query = query[3:]
		if strings.HasSuffix(query, "```") {
			query = query[:len(query)-3]
		}
		query = strings.TrimSpace(query)
	}
	if head, tail, found := strings.Cut(query, "\n"); found {
		if fenceLanguages[strings.ToLower(strings.TrimSpace(head))] {
			query = strings.TrimSpace(tail)
		}
	}
	return query
}

// splitColumns parses a comma-separated string or list column config.
func (c *MySQLConnector) splitColumns(value any) []string {
	switch typed := value.(type) {
	case string:
		parts := strings.Split(typed, ",")
		columns := make([]string, 0, len(parts))
		for _, part := range parts {
			if column := strings.TrimSpace(part); column != "" {
				columns = append(columns, column)
			}
		}
		return columns
	case []any:
		columns := make([]string, 0, len(typed))
		for _, item := range typed {
			if column := strings.TrimSpace(stringConfig(item)); column != "" {
				columns = append(columns, column)
			}
		}
		return columns
	}
	return nil
}

type mysqlSyncSession struct {
	connector  *MySQLConnector
	db         *sql.DB
	queries    []string
	queryNames []string
	// orderedFlags[i] reports whether queries[i] carries a stable ORDER BY.
	orderedFlags []bool
	// fallbackQueries[i] is the unordered variant of queries[i], used when a
	// custom SQL query does not expose the configured ordering column.
	fallbackQueries []string
	queryIndex      int
	// lastDocQuery is the index of the query that produced the most recently
	// appended document, used to checkpoint against the right query name even
	// when later queries in the batch contributed no documents.
	lastDocQuery int
	rows         *sql.Rows
	batchSize    int

	orderColumn       string
	checkpointEnabled bool
	orderable         bool
	resume            *rdbmsResumeCursor
	resumePending     bool
}

// NextBatch returns the next MySQL document batch.
func (s *mysqlSyncSession) NextBatch(ctx context.Context) (SyncBatch, error) {
	documents := make([]SourceDocument, 0, s.batchSize)
	for len(documents) < s.batchSize {
		if s.rows == nil {
			if s.queryIndex >= len(s.queries) {
				if len(documents) == 0 {
					return s.endOfStream()
				}
				break
			}
			if err := s.openNextQuery(ctx); err != nil {
				return SyncBatch{}, err
			}
		}
		if !s.rows.Next() {
			if err := s.rows.Err(); err != nil {
				s.closeRows()
				return SyncBatch{}, err
			}
			s.closeRows()
			continue
		}
		row, columns, err := s.connector.scanRow(s.rows)
		if err != nil {
			// Skip rows that fail to convert (mirrors Python).
			continue
		}
		table := ""
		if i := s.queryIndex - 1; i >= 0 && i < len(s.queryNames) {
			table = s.queryNames[i]
		}
		projected := *s.connector
		projected.contentColumns = s.connector.project(table, columns, s.connector.contentColumnsForRow(row, columns))
		projected.metadataColumns = s.connector.project(table, columns, s.connector.metadataColumns)
		if len(projected.contentColumns) == 0 {
			return SyncBatch{}, fmt.Errorf("表 %s 没有可输出的内容列，请检查字段设置", table)
		}
		if doc, ok := projected.rowToSourceDocument(row, columns); ok {
			if doc.Metadata == nil {
				doc.Metadata = map[string]any{}
			}
			if table != "" {
				doc.Metadata["table"] = table
			}

			if !s.includeResumed(doc) {
				continue
			}
			documents = append(documents, doc)
			s.lastDocQuery = s.queryIndex - 1
		}
	}
	if len(documents) == 0 {
		return s.endOfStream()
	}
	return SyncBatch{Documents: documents, Checkpoint: s.batchCheckpoint(documents[len(documents)-1])}, nil
}

// Close closes the MySQL sync session.
func (s *mysqlSyncSession) Close() error {
	s.closeRows()
	return s.db.Close()
}

// openNextQuery runs the next base query. When a custom SQL query does not
// expose the configured ordering column (MySQL error 1054), it falls back to
// the unordered query and stops checkpointing so the remaining stream is never
// resumed against a non-deterministic order. A pending resume never falls back:
// the ordering that produced the anchor is gone, so the window restarts.
func (s *mysqlSyncSession) openNextQuery(ctx context.Context) error {
	idx := s.queryIndex
	s.queryIndex++
	rows, err := s.db.QueryContext(ctx, s.queries[idx])
	if err != nil {
		if s.orderedFlags[idx] && isMySQLUnknownColumn(err) {
			if s.resumePending {
				return fmt.Errorf("MySQL sync resume query lost its ordering column: %w", ErrSyncResumeInvalid)
			}
			s.checkpointEnabled = false
			rows, err = s.db.QueryContext(ctx, s.fallbackQueries[idx])
			if err != nil {
				return fmt.Errorf("MySQL query failed: %w", err)
			}
			s.orderable = false
			s.rows = rows
			return nil
		}
		return fmt.Errorf("MySQL query failed: %w", err)
	}
	s.orderable = s.orderedFlags[idx]
	s.rows = rows
	return nil
}

// closeRows releases the current result set.
func (s *mysqlSyncSession) closeRows() {
	if s.rows != nil {
		s.rows.Close()
		s.rows = nil
	}
}

// applyResume positions the session after the last committed batch. The
// cursor's query and ordering column must still exist, otherwise the runner
// restarts the task window.
func (s *mysqlSyncSession) applyResume(checkpoint *SyncCheckpoint) error {
	if checkpoint == nil {
		return nil
	}
	cursor, err := parseRDBMSCursor(checkpoint.Cursor)
	if err != nil {
		return err
	}
	if s.orderColumn == "" || cursor.Order != s.orderColumn {
		return fmt.Errorf("MySQL sync resume ordering changed from %q to %q: %w", cursor.Order, s.orderColumn, ErrSyncResumeInvalid)
	}
	idx := -1
	for i, name := range s.queryNames {
		if name == cursor.Query {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("MySQL sync resume query %q no longer exists: %w", cursor.Query, ErrSyncResumeInvalid)
	}
	s.queryIndex = idx
	s.resume = &cursor
	s.resumePending = true
	return nil
}

// includeResumed reports whether doc should be emitted. While a resume is
// pending, every row before (and including) the anchor is skipped because it
// was already committed.
func (s *mysqlSyncSession) includeResumed(doc SourceDocument) bool {
	if !s.resumePending {
		return true
	}
	if s.resume != nil && doc.SourceID == s.resume.SourceID {
		s.resumePending = false
		return false
	}
	return false
}

// batchCheckpoint builds the checkpoint for a batch whose last row is doc.
// Batches from a non-deterministic (unordered) query never carry a checkpoint.
func (s *mysqlSyncSession) batchCheckpoint(doc SourceDocument) *SyncCheckpoint {
	if !s.checkpointEnabled || !s.orderable {
		return nil
	}
	queryName := ""
	if idx := s.lastDocQuery; idx >= 0 && idx < len(s.queryNames) {
		queryName = s.queryNames[idx]
	}
	updatedAt := doc.UpdatedAt
	return &SyncCheckpoint{
		Cursor:    encodeRDBMSCursor(queryName, s.orderColumn, doc.SourceID),
		SourceID:  doc.SourceID,
		UpdatedAt: &updatedAt,
	}
}

// endOfStream returns io.EOF when the stream is exhausted, or
// ErrSyncResumeInvalid when a pending resume anchor was never found.
func (s *mysqlSyncSession) endOfStream() (SyncBatch, error) {
	if s.resumePending {
		anchor := ""
		if s.resume != nil {
			anchor = s.resume.SourceID
		}
		return SyncBatch{}, fmt.Errorf("MySQL resume anchor %q was not found in the current result: %w", anchor, ErrSyncResumeInvalid)
	}
	return SyncBatch{}, io.EOF
}

// isMySQLUnknownColumn reports whether err is MySQL error 1054 (unknown column
// in the order/result), used to detect custom queries that do not expose the
// configured ordering column.
func isMySQLUnknownColumn(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1054
}

type mysqlPruneSession struct {
	bases      []rdbmsQuery
	connector  *MySQLConnector
	db         *sql.DB
	queries    []string
	queryIndex int
	rows       *sql.Rows
	batchSize  int
}

// NextBatch returns the next MySQL prune snapshot batch.
func (s *mysqlPruneSession) NextBatch(ctx context.Context) (PruneBatch, error) {
	documents := make([]SlimDocument, 0, s.batchSize)
	for len(documents) < s.batchSize {
		if s.rows == nil {
			if s.queryIndex >= len(s.queries) {
				if len(documents) == 0 {
					return PruneBatch{}, io.EOF
				}
				break
			}
			if err := s.openNextQuery(ctx); err != nil {
				return PruneBatch{}, err
			}
		}
		if !s.rows.Next() {
			if err := s.rows.Err(); err != nil {
				s.closeRows()
				return PruneBatch{}, err
			}
			s.closeRows()
			continue
		}
		row, columns, err := s.connector.scanRow(s.rows)
		if err != nil {
			continue
		}
		projected := *s.connector
		if i := s.queryIndex - 1; s.connector.idColumn == "" && i >= 0 && i < len(s.bases) {
			projected.contentColumns = s.connector.project(s.bases[i].name, columns, s.connector.contentColumnsForRow(row, columns))
			if len(projected.contentColumns) == 0 {
				return PruneBatch{}, fmt.Errorf("没有可输出的内容列，已停止清理")
			}
		}
		documents = append(documents, SlimDocument{SourceID: projected.buildDocumentID(row, columns)})
	}
	return PruneBatch{Documents: documents}, nil
}

// Close closes the MySQL prune session.
func (s *mysqlPruneSession) Close() error {
	s.closeRows()
	return s.db.Close()
}

// openNextQuery runs the next slim query.
func (s *mysqlPruneSession) openNextQuery(ctx context.Context) error {
	query := s.queries[s.queryIndex]
	s.queryIndex++
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("MySQL query failed: %w", err)
	}
	s.rows = rows
	return nil
}

// closeRows releases the current result set.
func (s *mysqlPruneSession) closeRows() {
	if s.rows != nil {
		s.rows.Close()
		s.rows = nil
	}
}

func (c *MySQLConnector) openTableXLSXSync(ctx context.Context, request SyncRequest) (SyncSession, error) {
	db, err := c.open()
	if err != nil {
		return nil, err
	}
	bases, err := c.baseQueries(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	queries := c.buildTableSyncQueries(bases)
	orderColumn := c.tableSyncOrderColumn()
	session := &mysqlTableSyncSession{
		connector:         c,
		db:                db,
		queries:           queries,
		orderColumn:       orderColumn,
		checkpointEnabled: orderColumn != "",
	}
	if err := session.applyResume(request.Resume); err != nil {
		db.Close()
		return nil, err
	}
	return session, nil
}

// buildTableSyncQueries prepares full-table (or full custom query) snapshot
// queries without timestamp filtering so updates never overwrite a table
// workbook with a partial delta.
func (c *MySQLConnector) buildTableSyncQueries(bases []rdbmsQuery) []rdbmsSyncQuery {
	queries := make([]rdbmsSyncQuery, 0, len(bases))
	for _, base := range bases {
		if c.idColumn != "" {
			queries = append(queries, rdbmsSyncQuery{
				name:     base.name,
				sql:      c.buildOrderedQuery(base.sql, c.idColumn),
				ordered:  true,
				fallback: c.wrapQuery(base.sql),
			})
			continue
		}
		queries = append(queries, rdbmsSyncQuery{
			name:    base.name,
			sql:     base.sql,
			ordered: c.maxRowsPerFile == 0,
		})
	}
	return queries
}

func (c *MySQLConnector) tableSyncOrderColumn() string {
	if c.idColumn != "" {
		return c.idColumn
	}
	if c.maxRowsPerFile == 0 {
		return "table"
	}
	return ""
}

func (c *MySQLConnector) tableExportColumns(columns []string) []string {
	if len(c.contentColumns) == 0 {
		out := make([]string, len(columns))
		copy(out, columns)
		return out
	}
	present := make(map[string]struct{}, len(columns))
	for _, col := range columns {
		present[col] = struct{}{}
	}
	selected := make([]string, 0, len(c.contentColumns))
	for _, col := range c.contentColumns {
		if _, ok := present[col]; ok {
			selected = append(selected, col)
		}
	}

	return selected
}

func (c *MySQLConnector) tableDocumentID(tableName string, partNum int, multiPart bool) string {
	base := fmt.Sprintf("mysql:%s:query", c.database)
	if tableName != "" {
		base = fmt.Sprintf("mysql:%s:table:%s", c.database, tableName)
	}
	if multiPart {
		return fmt.Sprintf("%s:part:%d", base, partNum)
	}
	return base
}

func (c *MySQLConnector) tableSemanticID(tableName string, partNum int, multiPart bool) string {
	base := fmt.Sprintf("%s_query", c.database)
	if tableName != "" {
		base = tableName
	}
	if multiPart {
		return fmt.Sprintf("%s_part_%03d", base, partNum)
	}
	return base
}

func sanitizeExcelSheetName(raw string) string {
	if raw == "" {
		return "Sheet1"
	}
	replacer := strings.NewReplacer(
		":", "_",
		"\\", "_",
		"/", "_",
		"?", "_",
		"*", "_",
		"[", "_",
		"]", "_",
	)
	cleaned := replacer.Replace(raw)
	cleaned = strings.Trim(cleaned, "' ")
	runes := []rune(cleaned)
	if len(runes) > 31 {
		cleaned = strings.Trim(string(runes[:31]), "' ")
	}
	if cleaned == "" {
		return "Sheet1"
	}
	return cleaned
}

func sanitizeExcelXMLString(s string) string {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			var buf strings.Builder
			buf.Grow(len(s))
			for _, r := range s {
				if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
					continue
				}
				if r == unicode.ReplacementChar {
					buf.WriteRune(r)
					continue
				}
				if r == 0xFFFE || r == 0xFFFF {
					continue
				}
				buf.WriteRune(r)
			}
			return buf.String()
		}
	}
	return s
}

func formatMySQLColumnsPreview(columns []string) string {
	const maxPreview = 10
	if len(columns) <= maxPreview {
		return strings.Join(columns, ", ")
	}
	return strings.Join(columns[:maxPreview], ", ") + ", ..."
}

func formatExcelCellValue(value any) string {
	if value == nil {
		return ""
	}
	if typed, ok := value.(time.Time); ok {
		return typed.Format("2006-01-02 15:04:05")
	}
	return sanitizeExcelXMLString(fmt.Sprint(value))
}

func tableFingerprint(sourceID, sheetName string, columns []string, rows [][]string) string {
	var h bytes.Buffer
	writeLenString := func(s string) {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(len(s)))
		_, _ = h.Write(buf[:])
		_, _ = h.Write([]byte(s))
	}
	writeLenInt := func(n int) {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(n))
		_, _ = h.Write(buf[:])
	}
	writeLenString(sourceID)
	writeLenString(sheetName)
	writeLenInt(len(columns))
	for _, col := range columns {
		writeLenString(col)
	}
	writeLenInt(len(rows))
	for _, row := range rows {
		for _, cell := range row {
			writeLenString(cell)
		}
	}
	return contentFingerprint(h.Bytes())
}

func buildMySQLTableXLSX(sheetName string, columns []string, rows [][]string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if sheetName == "" {
		sheetName = "Sheet1"
	}
	if sheetName != "Sheet1" {
		if err := f.SetSheetName("Sheet1", sheetName); err != nil {
			return nil, fmt.Errorf("set sheet name %q: %w", sheetName, err)
		}
	}
	sw, err := f.NewStreamWriter(sheetName)
	if err != nil {
		return nil, fmt.Errorf("create stream writer: %w", err)
	}
	header := make([]any, len(columns))
	for i, col := range columns {
		header[i] = sanitizeExcelXMLString(col)
	}
	if err := sw.SetRow("A1", header); err != nil {
		return nil, fmt.Errorf("write header row: %w", err)
	}
	for i, row := range rows {
		cellValues := make([]any, len(row))
		for j, cell := range row {
			cellValues[j] = cell
		}
		axis, err := excelize.CoordinatesToCellName(1, i+2)
		if err != nil {
			return nil, fmt.Errorf("compute cell axis: %w", err)
		}
		if err := sw.SetRow(axis, cellValues); err != nil {
			return nil, fmt.Errorf("write row %d: %w", i+2, err)
		}
	}
	if err := sw.Flush(); err != nil {
		return nil, fmt.Errorf("flush workbook stream: %w", err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, fmt.Errorf("serialize workbook: %w", err)
	}
	return buf.Bytes(), nil
}

type mysqlTableSyncSession struct {
	connector         *MySQLConnector
	db                *sql.DB
	queries           []rdbmsSyncQuery
	queryIndex        int
	currentQuery      rdbmsSyncQuery
	rows              *sql.Rows
	columns           []string
	exportColumns     []string
	peekedRow         map[string]any
	partNum           int
	multiPart         bool
	orderColumn       string
	checkpointEnabled bool
	orderable         bool
	resume            *rdbmsResumeCursor
	resumePending     bool
}

func (s *mysqlTableSyncSession) NextBatch(ctx context.Context) (SyncBatch, error) {
	limit := s.connector.maxRowsPerFile
	for {
		if s.rows == nil && s.peekedRow == nil {
			if s.queryIndex >= len(s.queries) {
				return s.endOfStream()
			}
			if err := s.openNextQuery(ctx); err != nil {
				return SyncBatch{}, err
			}
		}

		chunk := make([]map[string]any, 0)
		if s.peekedRow != nil {
			chunk = append(chunk, s.peekedRow)
			s.peekedRow = nil
		}

		for s.rows != nil && (limit == 0 || len(chunk) < limit) {
			row, ok, err := s.readNextValidRow()
			if err != nil {
				return SyncBatch{}, err
			}
			if !ok {
				break
			}
			chunk = append(chunk, row)
		}

		if len(chunk) == 0 {
			continue
		}

		if s.rows != nil && limit > 0 && len(chunk) == limit {
			peeked, ok, err := s.readNextValidRow()
			if err != nil {
				return SyncBatch{}, err
			}
			if ok {
				s.peekedRow = peeked
			}
		}

		s.partNum++
		if s.partNum == 1 && s.peekedRow != nil {
			s.multiPart = true
		}

		sourceID := s.connector.tableDocumentID(s.currentQuery.name, s.partNum, s.multiPart)
		if !s.includeResumed(sourceID) {
			continue
		}

		sheetName := sanitizeExcelSheetName(s.currentQuery.name)
		formattedRows := make([][]string, len(chunk))
		var maxTS time.Time
		hasTS := false
		for i, row := range chunk {
			out := make([]string, len(s.exportColumns))
			for j, col := range s.exportColumns {
				out[j] = formatExcelCellValue(row[col])
			}
			formattedRows[i] = out
			if s.connector.timestampColumn != "" {
				if ts, ok := row[s.connector.timestampColumn].(time.Time); ok {
					utc := ts.UTC()
					if !hasTS || utc.After(maxTS) {
						maxTS = utc
						hasTS = true
					}
				}
			}
		}

		blob, err := buildMySQLTableXLSX(sheetName, s.exportColumns, formattedRows)
		if err != nil {
			return SyncBatch{}, err
		}

		updatedAt := time.Now().UTC()
		if hasTS {
			updatedAt = maxTS
		}
		metadata := map[string]any{
			"database":     s.connector.database,
			"row_count":    strconv.Itoa(len(chunk)),
			"column_count": strconv.Itoa(len(s.exportColumns)),
			"columns":      formatMySQLColumnsPreview(s.exportColumns),
		}
		if s.currentQuery.name != "" {
			metadata["table"] = s.currentQuery.name
		}
		if s.multiPart {
			metadata["part"] = strconv.Itoa(s.partNum)
		}

		doc := SourceDocument{
			SourceID:           sourceID,
			SemanticIdentifier: s.connector.tableSemanticID(s.currentQuery.name, s.partNum, s.multiPart),
			Extension:          ".xlsx",
			Blob:               blob,
			UpdatedAt:          updatedAt,
			SizeBytes:          int64(len(blob)),
			Metadata:           metadata,
			Fingerprint:        tableFingerprint(sourceID, sheetName, s.exportColumns, formattedRows),
		}
		return SyncBatch{
			Documents:  []SourceDocument{doc},
			Checkpoint: s.batchCheckpoint(s.currentQuery.name, doc),
		}, nil
	}
}

func (s *mysqlTableSyncSession) readNextValidRow() (map[string]any, bool, error) {
	for s.rows != nil {
		if !s.rows.Next() {
			if err := s.rows.Err(); err != nil {
				s.closeRows()
				return nil, false, err
			}
			s.closeRows()
			return nil, false, nil
		}
		row, columns, err := s.connector.scanRow(s.rows)
		if err != nil {
			continue
		}
		if s.columns == nil {
			s.columns = columns
			s.exportColumns = s.connector.project(s.currentQuery.name, columns, s.connector.tableExportColumns(columns))
			if len(s.exportColumns) == 0 {
				return nil, false, fmt.Errorf("表 %s 没有可导出的字段，请检查字段设置", s.currentQuery.name)
			}
		}
		return row, true, nil
	}
	return nil, false, nil
}

func (s *mysqlTableSyncSession) openNextQuery(ctx context.Context) error {
	q := s.queries[s.queryIndex]
	s.queryIndex++
	s.currentQuery = q
	s.columns = nil
	s.exportColumns = nil
	s.peekedRow = nil
	s.partNum = 0
	s.multiPart = false

	rows, err := s.db.QueryContext(ctx, q.sql)
	if err != nil {
		if q.ordered && q.fallback != "" && isMySQLUnknownColumn(err) {
			if s.resumePending {
				return fmt.Errorf("MySQL sync resume query lost its ordering column: %w", ErrSyncResumeInvalid)
			}
			s.checkpointEnabled = false
			rows, err = s.db.QueryContext(ctx, q.fallback)
			if err != nil {
				return fmt.Errorf("MySQL query failed: %w", err)
			}
			s.orderable = false
			s.rows = rows
			return nil
		}
		return fmt.Errorf("MySQL query failed: %w", err)
	}
	s.orderable = q.ordered
	s.rows = rows
	return nil
}

func (s *mysqlTableSyncSession) closeRows() {
	if s.rows != nil {
		s.rows.Close()
		s.rows = nil
	}
}

func (s *mysqlTableSyncSession) Close() error {
	s.closeRows()
	return s.db.Close()
}

func (s *mysqlTableSyncSession) applyResume(checkpoint *SyncCheckpoint) error {
	if checkpoint == nil {
		return nil
	}
	cursor, err := parseRDBMSCursor(checkpoint.Cursor)
	if err != nil {
		return err
	}
	if s.orderColumn == "" || cursor.Order != s.orderColumn {
		return fmt.Errorf("MySQL sync resume ordering changed from %q to %q: %w", cursor.Order, s.orderColumn, ErrSyncResumeInvalid)
	}
	idx := -1
	for i, q := range s.queries {
		if q.name == cursor.Query {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("MySQL sync resume query %q no longer exists: %w", cursor.Query, ErrSyncResumeInvalid)
	}
	s.queryIndex = idx
	s.resume = &cursor
	s.resumePending = true
	return nil
}

func (s *mysqlTableSyncSession) includeResumed(sourceID string) bool {
	if !s.resumePending {
		return true
	}
	if s.resume != nil && sourceID == s.resume.SourceID {
		s.resumePending = false
		return false
	}
	return false
}

func (s *mysqlTableSyncSession) batchCheckpoint(queryName string, doc SourceDocument) *SyncCheckpoint {
	if !s.checkpointEnabled || !s.orderable {
		return nil
	}
	updatedAt := doc.UpdatedAt
	return &SyncCheckpoint{
		Cursor:    encodeRDBMSCursor(queryName, s.orderColumn, doc.SourceID),
		SourceID:  doc.SourceID,
		UpdatedAt: &updatedAt,
	}
}

func (s *mysqlTableSyncSession) endOfStream() (SyncBatch, error) {
	if s.resumePending {
		anchor := ""
		if s.resume != nil {
			anchor = s.resume.SourceID
		}
		return SyncBatch{}, fmt.Errorf("MySQL resume anchor %q was not found in the current result: %w", anchor, ErrSyncResumeInvalid)
	}
	return SyncBatch{}, io.EOF
}

func (c *MySQLConnector) openTableXLSXPrune(ctx context.Context, _ PruneRequest) (PruneSession, error) {
	db, err := c.open()
	if err != nil {
		return nil, err
	}
	bases, err := c.baseQueries(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	docs := make([]SlimDocument, 0, len(bases))
	for _, base := range bases {
		countSQL := fmt.Sprintf("SELECT COUNT(*) FROM (%s) AS ragflow_src", c.stripOrderBy(base.sql))
		var count int
		if err := db.QueryRowContext(ctx, countSQL).Scan(&count); err != nil {
			db.Close()
			return nil, fmt.Errorf("MySQL count query failed: %w", err)
		}
		if count <= 0 {
			continue
		}
		if c.maxRowsPerFile == 0 || count <= c.maxRowsPerFile {
			docs = append(docs, SlimDocument{SourceID: c.tableDocumentID(base.name, 1, false)})
			continue
		}
		parts := (count + c.maxRowsPerFile - 1) / c.maxRowsPerFile
		for p := 1; p <= parts; p++ {
			docs = append(docs, SlimDocument{SourceID: c.tableDocumentID(base.name, p, true)})
		}
	}
	return &mysqlTablePruneSession{
		db:        db,
		documents: docs,
		batchSize: c.batchSize,
	}, nil
}

type mysqlTablePruneSession struct {
	db        *sql.DB
	documents []SlimDocument
	offset    int
	batchSize int
}

func (s *mysqlTablePruneSession) NextBatch(_ context.Context) (PruneBatch, error) {
	if s.offset >= len(s.documents) {
		return PruneBatch{}, io.EOF
	}
	end := s.offset + s.batchSize
	if end > len(s.documents) {
		end = len(s.documents)
	}
	batch := s.documents[s.offset:end]
	s.offset = end
	return PruneBatch{Documents: batch}, nil
}

func (s *mysqlTablePruneSession) Close() error {
	return s.db.Close()
}
