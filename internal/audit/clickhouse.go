//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/server"
)

type PermissionAuditEvent struct {
	ID               string `json:"id"`
	SchemaVersion    uint16 `json:"schema_version"`
	TenantID         string `json:"tenant_id"`
	EventType        string `json:"event_type"`
	Category         string `json:"category"`
	ActorUserID      string `json:"actor_user_id"`
	ActorEmail       string `json:"actor_email"`
	TargetType       string `json:"target_type"`
	TargetID         string `json:"target_id"`
	ResourceKind     string `json:"resource_kind"`
	ResourceID       string `json:"resource_id"`
	ActionType       string `json:"action_type"`
	BeforePermission int32  `json:"before_permission"`
	AfterPermission  int32  `json:"after_permission"`
	BeforeJSON       string `json:"before_json"`
	AfterJSON        string `json:"after_json"`
	TraceID          string `json:"trace_id"`
	ClientIP         string `json:"client_ip"`
	CreateTime       string `json:"create_time"`
}

type RequestAuditEvent struct {
	ID             string `json:"id"`
	TenantID       string `json:"tenant_id"`
	UserID         string `json:"user_id"`
	UserEmail      string `json:"user_email"`
	Action         string `json:"action"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	ResourceKind   string `json:"resource_kind"`
	ResourceID     string `json:"resource_id"`
	SafeParamsJSON string `json:"safe_params_json"`
	StatusCode     uint16 `json:"status_code"`
	ErrorCode      int32  `json:"error_code"`
	LatencyMs      uint32 `json:"latency_ms"`
	ClientIP       string `json:"client_ip"`
	TraceID        string `json:"trace_id"`
	CreateTime     string `json:"create_time"`
}

type AuditFilter struct {
	TenantID  string
	ActorID   string
	Category  string
	EventType string
	Action    string
	Keyword   string
	StartTime string
	EndTime   string
	Page      int
	PageSize  int
}

type Client struct {
	baseURL    string
	user       string
	password   string
	database   string
	httpClient *http.Client

	reqCh       chan RequestAuditEvent
	droppedReqs atomic.Int64
	schemaOnce  sync.Once
	schemaErr   error
}

var (
	defaultMu     sync.RWMutex
	defaultClient *Client
)

// InitDefault initializes the global ClickHouse audit client from server config.
func InitDefault(ctx context.Context) error {
	cfg := server.GetConfig().GetClickhouseConfig()
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = strings.TrimSpace(os.Getenv("CLICKHOUSE_HOST"))
	}
	if host == "" {
		return nil
	}
	httpPort := 8123
	if envPort := strings.TrimSpace(os.Getenv("CLICKHOUSE_HTTP_PORT")); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil && p > 0 {
			httpPort = p
		}
	} else if cfg.Port > 0 && cfg.Port != 9000 {
		httpPort = cfg.Port
	}
	dbName := strings.TrimSpace(cfg.Database)
	if dbName == "" {
		dbName = "ragflow"
	}
	baseURL := fmt.Sprintf("http://%s:%d", host, httpPort)
	c := NewClient(baseURL, cfg.User, cfg.Password, dbName)
	if err := c.EnsureSchema(ctx); err != nil {
		// Keep client registered so subsequent requests can retry once ClickHouse is up.
		SetDefault(c)
		return err
	}
	SetDefault(c)
	return nil
}

func SetDefault(c *Client) {
	defaultMu.Lock()
	defaultClient = c
	defaultMu.Unlock()
}

func Default() *Client {
	defaultMu.RLock()
	c := defaultClient
	defaultMu.RUnlock()
	return c
}

func NewClient(baseURL, user, password, database string) *Client {
	c := &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		user:     user,
		password: password,
		database: database,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		reqCh: make(chan RequestAuditEvent, 4096),
	}
	go c.runRequestFlusher()
	return c
}

func (c *Client) DroppedRequestEvents() int64 {
	if c == nil {
		return 0
	}
	return c.droppedReqs.Load()
}

func (c *Client) EnsureSchema(ctx context.Context) error {
	if c == nil {
		return nil
	}
	c.schemaOnce.Do(func() {
		if err := c.execSQL(ctx, fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s", sanitizeIdent(c.database)), false); err != nil {
			c.schemaErr = err
			return
		}
		permDDL := `CREATE TABLE IF NOT EXISTS permission_audit_log (
			id                String,
			schema_version    UInt16 DEFAULT 1,
			tenant_id         String,
			event_type        LowCardinality(String),
			category          LowCardinality(String),
			actor_user_id     String,
			actor_email       String,
			target_type       LowCardinality(String),
			target_id         String,
			resource_kind     LowCardinality(String),
			resource_id       String,
			action_type       LowCardinality(String),
			before_permission Int32,
			after_permission  Int32,
			before_json       String,
			after_json        String,
			trace_id          String,
			client_ip         String,
			create_time       DateTime64(3, 'UTC')
		) ENGINE = MergeTree()
		PARTITION BY toYYYYMM(create_time)
		ORDER BY (tenant_id, create_time, id)
		TTL toDateTime(create_time) + INTERVAL 365 DAY`
		if err := c.execSQL(ctx, permDDL, true); err != nil {
			c.schemaErr = err
			return
		}
		reqDDL := `CREATE TABLE IF NOT EXISTS request_audit_log (
			id                String,
			tenant_id         String,
			user_id           String,
			user_email        String,
			action            LowCardinality(String),
			method            LowCardinality(String),
			path              String,
			resource_kind     LowCardinality(String),
			resource_id       String,
			safe_params_json  String,
			status_code       UInt16,
			error_code        Int32,
			latency_ms        UInt32,
			client_ip         String,
			trace_id          String,
			create_time       DateTime64(3, 'UTC')
		) ENGINE = MergeTree()
		PARTITION BY toYYYYMM(create_time)
		ORDER BY (tenant_id, create_time, id)
		TTL toDateTime(create_time) + INTERVAL 365 DAY`
		if err := c.execSQL(ctx, reqDDL, true); err != nil {
			c.schemaErr = err
			return
		}
	})
	return c.schemaErr
}

func (c *Client) WritePermissionEvent(ctx context.Context, ev PermissionAuditEvent) error {
	if c == nil {
		return nil
	}
	if ev.ID == "" {
		ev.ID = common.GenerateToken()
	}
	if ev.SchemaVersion == 0 {
		ev.SchemaVersion = 1
	}
	if ev.CreateTime == "" {
		ev.CreateTime = time.Now().UTC().Format("2006-01-02 15:04:05.000")
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return c.insertJSONEachRow(ctx, "permission_audit_log", payload)
}

func (c *Client) EnqueueRequestEvent(ev RequestAuditEvent) {
	if c == nil {
		return
	}
	if ev.ID == "" {
		ev.ID = common.GenerateToken()
	}
	if ev.CreateTime == "" {
		ev.CreateTime = time.Now().UTC().Format("2006-01-02 15:04:05.000")
	}
	select {
	case c.reqCh <- ev:
	default:
		c.droppedReqs.Add(1)
	}
}

func (c *Client) runRequestFlusher() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	batch := make([]RequestAuditEvent, 0, 200)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		var buf bytes.Buffer
		for _, ev := range batch {
			if b, err := json.Marshal(ev); err == nil {
				buf.Write(b)
				buf.WriteByte('\n')
			}
		}
		batch = batch[:0]
		if buf.Len() == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.insertJSONEachRow(ctx, "request_audit_log", buf.Bytes())
	}
	for {
		select {
		case ev := <-c.reqCh:
			batch = append(batch, ev)
			if len(batch) >= 200 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

type chJSONResponse[T any] struct {
	Data                    []T    `json:"data"`
	RowsBeforeLimitAtLeast  uint64 `json:"rows_before_limit_at_least"`
}

func (c *Client) QueryPermissionEvents(ctx context.Context, filter AuditFilter) ([]PermissionAuditEvent, int64, error) {
	if c == nil {
		return []PermissionAuditEvent{}, 0, nil
	}
	page, size := normalizeAuditPage(filter.Page, filter.PageSize)
	where := buildWhereClauses(filter, true)
	sql := fmt.Sprintf(
		"SELECT id, schema_version, tenant_id, event_type, category, actor_user_id, actor_email, target_type, target_id, resource_kind, resource_id, action_type, before_permission, after_permission, before_json, after_json, trace_id, client_ip, toString(create_time) AS create_time FROM permission_audit_log WHERE %s ORDER BY create_time DESC, id DESC LIMIT %d OFFSET %d FORMAT JSON",
		where, size, (page-1)*size,
	)
	body, err := c.querySQL(ctx, sql)
	if err != nil {
		return nil, 0, err
	}
	var resp chJSONResponse[PermissionAuditEvent]
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, 0, err
	}
	if resp.Data == nil {
		resp.Data = []PermissionAuditEvent{}
	}
	return resp.Data, int64(resp.RowsBeforeLimitAtLeast), nil
}

func (c *Client) QueryRequestEvents(ctx context.Context, filter AuditFilter) ([]RequestAuditEvent, int64, error) {
	if c == nil {
		return []RequestAuditEvent{}, 0, nil
	}
	page, size := normalizeAuditPage(filter.Page, filter.PageSize)
	where := buildWhereClauses(filter, false)
	sql := fmt.Sprintf(
		"SELECT id, tenant_id, user_id, user_email, action, method, path, resource_kind, resource_id, safe_params_json, status_code, error_code, latency_ms, client_ip, trace_id, toString(create_time) AS create_time FROM request_audit_log WHERE %s ORDER BY create_time DESC, id DESC LIMIT %d OFFSET %d FORMAT JSON",
		where, size, (page-1)*size,
	)
	body, err := c.querySQL(ctx, sql)
	if err != nil {
		return nil, 0, err
	}
	var resp chJSONResponse[RequestAuditEvent]
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, 0, err
	}
	if resp.Data == nil {
		resp.Data = []RequestAuditEvent{}
	}
	return resp.Data, int64(resp.RowsBeforeLimitAtLeast), nil
}

func normalizeAuditPage(page, size int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 500 {
		size = 500
	}
	return page, size
}

func buildWhereClauses(filter AuditFilter, isPerm bool) string {
	clauses := []string{fmt.Sprintf("tenant_id = '%s'", escapeCHString(filter.TenantID))}
	if filter.ActorID != "" {
		col := "user_id"
		if isPerm {
			col = "actor_user_id"
		}
		clauses = append(clauses, fmt.Sprintf("%s = '%s'", col, escapeCHString(filter.ActorID)))
	}
	if isPerm && filter.Category != "" {
		clauses = append(clauses, fmt.Sprintf("category = '%s'", escapeCHString(filter.Category)))
	}
	if isPerm && filter.EventType != "" {
		clauses = append(clauses, fmt.Sprintf("event_type = '%s'", escapeCHString(filter.EventType)))
	}
	if !isPerm && filter.Action != "" {
		clauses = append(clauses, fmt.Sprintf("action = '%s'", escapeCHString(filter.Action)))
	}
	if filter.StartTime != "" {
		clauses = append(clauses, fmt.Sprintf("create_time >= parseDateTime64BestEffort('%s', 3, 'UTC')", escapeCHString(filter.StartTime)))
	}
	if filter.EndTime != "" {
		clauses = append(clauses, fmt.Sprintf("create_time <= parseDateTime64BestEffort('%s', 3, 'UTC')", escapeCHString(filter.EndTime)))
	}
	if filter.Keyword != "" {
		kw := escapeCHString(strings.ToLower(filter.Keyword))
		if isPerm {
			clauses = append(clauses, fmt.Sprintf("(positionCaseInsensitive(event_type, '%s') > 0 OR positionCaseInsensitive(actor_email, '%s') > 0 OR positionCaseInsensitive(resource_id, '%s') > 0 OR positionCaseInsensitive(target_id, '%s') > 0)", kw, kw, kw, kw))
		} else {
			clauses = append(clauses, fmt.Sprintf("(positionCaseInsensitive(action, '%s') > 0 OR positionCaseInsensitive(user_email, '%s') > 0 OR positionCaseInsensitive(path, '%s') > 0 OR positionCaseInsensitive(resource_id, '%s') > 0)", kw, kw, kw, kw))
		}
	}
	return strings.Join(clauses, " AND ")
}

func (c *Client) execSQL(ctx context.Context, query string, useDB bool) error {
	_, err := c.doHTTP(ctx, query, nil, useDB)
	return err
}

func (c *Client) querySQL(ctx context.Context, query string) ([]byte, error) {
	return c.doHTTP(ctx, query, nil, true)
}

func (c *Client) insertJSONEachRow(ctx context.Context, table string, ndjson []byte) error {
	q := fmt.Sprintf("INSERT INTO %s FORMAT JSONEachRow", sanitizeIdent(table))
	_, err := c.doHTTP(ctx, q, ndjson, true)
	return err
}

func (c *Client) doHTTP(ctx context.Context, query string, body []byte, useDB bool) ([]byte, error) {
	params := url.Values{}
	params.Set("query", query)
	if useDB && c.database != "" {
		params.Set("database", c.database)
	}
	endpoint := c.baseURL + "/?" + params.Encode()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, reader)
	if err != nil {
		return nil, err
	}
	if c.user != "" {
		req.Header.Set("X-ClickHouse-User", c.user)
	}
	if c.password != "" {
		req.Header.Set("X-ClickHouse-Key", c.password)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("clickhouse http %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return respBody, nil
}

func escapeCHString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "ragflow"
	}
	return b.String()
}
