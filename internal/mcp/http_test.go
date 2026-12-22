package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"ragflow/internal/permission"
)

type headerTransport struct {
	base http.RoundTripper
	key  string
}

func (t headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.key)
	return t.base.RoundTrip(r)
}
func clientSession(t *testing.T, url, transport, key string) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "parity-test", Version: "1"}, nil)
	hc := &http.Client{Transport: headerTransport{http.DefaultTransport, key}}
	var tr sdk.Transport
	if transport == "sse" {
		tr = &sdk.SSEClientTransport{Endpoint: url + "/sse", HTTPClient: hc}
	} else {
		tr = &sdk.StreamableClientTransport{Endpoint: url + "/mcp", HTTPClient: hc}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	ss, err := client.Connect(ctx, tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	return ss
}
func TestSDKTransportsAndTools(t *testing.T) {
	for _, mode := range []string{"json", "stream", "sse"} {
		t.Run(mode, func(t *testing.T) {
			var retrieval RetrievalRequest
			factory := func() Connector {
				return NewServiceConnector(
					func(ctx context.Context, page, size int, _ string, _ bool) ([]map[string]any, int64, error) {
						user := permission.UserIDFromContext(ctx)
						if user == "empty" {
							return nil, 0, nil
						}
						return []map[string]any{{"id": user, "name": "Dataset", "description": nil}}, 1, nil
					}, func(context.Context, int, int, string, bool) ([]map[string]any, int64, error) {
						return nil, 0, nil
					},
					func(ctx context.Context, req RetrievalRequest) (string, error) {
						retrieval = req
						return `{"chunks":[],"query_info":{"question":"hello"}}`, nil
					}, func(ctx context.Context, req AskRequest) (json.RawMessage, error) {
						if permission.UserIDFromContext(ctx) != "alice" || req.ChatID != "chat" || req.SessionID != "session" || req.Question != "follow-up" {
							return nil, fmt.Errorf("unexpected ask request: %+v", req)
						}
						return json.RawMessage(`{"answer":"grounded [1]","session_id":"session","citations":[{"number":1}]}`), nil
					})
			}
			h := NewHandler(func(ctx context.Context, key string) (context.Context, error) {
				if key == "" || key == "invalid" {
					return nil, fmt.Errorf("denied")
				}
				return permission.WithIdentity(ctx, key, "org"), nil
			}, factory, Options{SSE: true, StreamableHTTP: true, JSONResponse: mode == "json"})
			hs := httptest.NewServer(h)
			defer hs.Close()
			defer h.Close()
			ss := clientSession(t, hs.URL, mode, "alice")
			tools, err := ss.ListTools(t.Context(), nil)
			if err != nil || len(tools.Tools) != 4 {
				t.Fatalf("tools=%v err=%v", tools, err)
			}
			if tools.CacheScope != "private" {
				t.Fatalf("cacheScope=%q", tools.CacheScope)
			}
			var expected []*sdk.Tool
			if err := json.Unmarshal(toolsJSON, &expected); err != nil {
				t.Fatal(err)
			}
			for i, tool := range tools.Tools {
				got, _ := json.Marshal(tool.InputSchema)
				want, _ := json.Marshal(expected[i].InputSchema)
				if string(got) != string(want) {
					t.Fatalf("schema mismatch: %s vs %s", got, want)
				}
				if tool.Name == "zs-rag_retrieval" {
					var schema struct {
						Properties map[string]json.RawMessage `json:"properties"`
					}
					if err := json.Unmarshal(got, &schema); err != nil {
						t.Fatal(err)
					}
					if _, ok := schema.Properties["force_refresh"]; ok {
						t.Fatal("retrieval advertises force_refresh")
					}
				}
			}
			result, err := ss.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_retrieval", Arguments: map[string]any{"question": "hello"}})
			if err != nil || result.IsError {
				t.Fatalf("retrieval: %v %v", result, err)
			}
			if retrieval.Page != 1 || retrieval.PageSize != 10 || retrieval.TopK != 1024 || retrieval.SimilarityThreshold != .2 || retrieval.VectorSimilarityWeight != .3 {
				t.Fatalf("defaults: %+v", retrieval)
			}
			result, err = ss.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_ask", Arguments: map[string]any{
				"chat_id": "chat", "session_id": "session", "question": "follow-up",
			}})
			if err != nil || result.IsError {
				t.Fatalf("ask: %+v %v", result, err)
			}
			const askJSON = `{"answer":"grounded [1]","session_id":"session","citations":[{"number":1}]}`
			if result.Content[0].(*sdk.TextContent).Text != askJSON || result.StructuredContent.(map[string]any)["session_id"] != "session" {
				t.Fatalf("ask response: %+v", result)
			}
			result, err = ss.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_ask", Arguments: map[string]any{"question": "missing chat"}})
			if err != nil || !result.IsError {
				t.Fatalf("accepted ask without chat_id: %+v %v", result, err)
			}
			for _, name := range []string{"zs-rag_list_datasets", "zs-rag_list_chats"} {
				result, err := ss.CallTool(t.Context(), &sdk.CallToolParams{Name: name})
				if err != nil || result.IsError {
					t.Fatalf("%s: %v %v", name, result, err)
				}
				if name == "zs-rag_list_chats" {
					b, _ := json.Marshal(result)
					if !strings.Contains(string(b), `"text":""`) {
						t.Fatalf("empty text missing: %s", b)
					}
				}
			}
			for _, args := range []map[string]any{{}, {"question": 3}, {"question": "x", "page": 0}, {"question": "x", "page": 1.5}, {"question": "x", "page_size": 101}, {"question": "x", "top_k": 1025}, {"question": "x", "keyword": "true"}, {"question": "x", "dataset_ids": []any{3}}, {"question": "x", "similarity_threshold": -1}, {"question": "x", "force_refresh": true}, {"question": "x", "force_refresh": false}} {
				result, err := ss.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_retrieval", Arguments: args})
				if err != nil || !result.IsError {
					t.Fatalf("invalid input accepted: %v result=%v err=%v", args, result, err)
				}
			}
			if retrieval.Question != "hello" {
				t.Fatalf("invalid input reached retrieval: %+v", retrieval)
			}
			empty := clientSession(t, hs.URL, mode, "empty")
			result, err = empty.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_list_datasets"})
			if err != nil || result.IsError || result.Content[0].(*sdk.TextContent).Text != "" {
				t.Fatalf("empty: %v %v", result, err)
			}
		})
	}
}
func TestQuestionAnsweringEndpointExposesOnlyChatTools(t *testing.T) {
	var asked AskRequest
	h := NewHandler(func(ctx context.Context, key string) (context.Context, error) {
		return permission.WithIdentity(ctx, key, "org"), nil
	}, func() Connector {
		return NewServiceConnector(nil, func(context.Context, int, int, string, bool) ([]map[string]any, int64, error) {
			return []map[string]any{{"id": "chosen-chat", "name": "Example"}}, 1, nil
		}, nil, func(_ context.Context, req AskRequest) (json.RawMessage, error) {
			asked = req
			return json.RawMessage(`{"answer":"example","session_id":"session"}`), nil
		})
	}, Options{StreamableHTTP: true, JSONResponse: true, QuestionAnsweringOnly: true})
	hs := httptest.NewServer(h)
	defer hs.Close()
	defer h.Close()
	client := clientSession(t, hs.URL, "json", "alice")

	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 2 || tools.Tools[0].Name != "zs-rag_list_chats" || tools.Tools[1].Name != "zs-rag_ask" {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	published := PublishedTools(true)
	if len(published) != len(tools.Tools) {
		t.Fatalf("published tool count = %d, want %d", len(published), len(tools.Tools))
	}
	for i, tool := range published {
		if tool.Name != tools.Tools[i].Name || strings.Contains(tool.Description, "chosen-chat") {
			t.Fatalf("published tool %d = %+v", i, tool)
		}
	}
	chats, err := client.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_list_chats"})
	if err != nil || chats.IsError || !strings.Contains(chats.Content[0].(*sdk.TextContent).Text, "chosen-chat") {
		t.Fatalf("chats=%+v err=%v", chats, err)
	}
	for _, name := range []string{"zs-rag_retrieval", "zs-rag_list_datasets"} {
		result, err := client.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: map[string]any{"question": "example"}})
		if err != nil || !result.IsError || result.Content[0].(*sdk.TextContent).Text != "Tool not found: "+name {
			t.Fatalf("%s result=%+v err=%v", name, result, err)
		}
	}
	result, err := client.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_ask", Arguments: map[string]any{
		"chat_id": "chosen-chat", "question": "example",
	}})
	if err != nil || result.IsError || asked.ChatID != "chosen-chat" {
		t.Fatalf("result=%+v request=%+v err=%v", result, asked, err)
	}
}

func TestPublishedMCPExposesOnlyBoundAsk(t *testing.T) {
	const answerJSON = `{"chat_id":"chat","session_id":"session","message_id":"message","answer":"example [1]","citations":[{"number":1,"document_name":"source.txt","chunk_id":"chunk","excerpt":"example","url":"https://example.com/chunk?a=1&b=2"}]}`
	var calls int
	h := NewHandler(func(ctx context.Context, key string) (context.Context, error) {
		return permission.WithIdentity(ctx, key, "org"), nil
	},
		func() Connector { return nil }, Options{
			StreamableHTTP: true, JSONResponse: true,
			PublishedAssistant: &PublishedAssistant{
				Name:        "三国演义",
				Description: "覆盖三国演义中的人物与情节。",
				Ask: func(_ context.Context, input PublishedAskRequest) (json.RawMessage, error) {
					calls++
					if input.Question != "example" || (calls == 1 && input.SessionID != "") || (calls == 2 && input.SessionID != "session") {
						return nil, fmt.Errorf("unexpected ask input: %+v", input)
					}
					return json.RawMessage(answerJSON), nil
				},
			},
		})
	defer h.Close()
	server := httptest.NewServer(h)
	defer server.Close()
	client := clientSession(t, server.URL, "json", "alice")
	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "zs-rag_ask" {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	if tool := tools.Tools[0]; tool.Title != "三国演义问答" ||
		!strings.Contains(tool.Description, "三国演义") ||
		!strings.Contains(tool.Description, "覆盖三国演义中的人物与情节。") ||
		!strings.Contains(tool.Description, "session_id") ||
		!strings.Contains(tool.Description, "citations[].number") {
		t.Fatalf("unexpected tool metadata: %+v", tool)
	}
	inputSchema, _ := json.Marshal(tools.Tools[0].InputSchema)
	if !strings.Contains(string(inputSchema), "必须传入最近一次成功返回的 session_id") {
		t.Fatalf("missing session instructions: %s", inputSchema)
	}
	outputSchema, _ := json.Marshal(tools.Tools[0].OutputSchema)
	if !strings.Contains(string(outputSchema), `"required":["chat_id","session_id","message_id","answer","citations"]`) ||
		!strings.Contains(string(outputSchema), "保留完整地址和全部查询参数") {
		t.Fatalf("missing output schema details: %s", outputSchema)
	}
	arguments := map[string]any{"question": "example"}
	for call := 1; call <= 2; call++ {
		result, err := client.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_ask", Arguments: arguments})
		if err != nil || result.IsError || calls != call {
			t.Fatalf("valid ask result=%+v calls=%d err=%v", result, calls, err)
		}
		payload, ok := result.StructuredContent.(map[string]any)
		if !ok || payload["session_id"] != "session" || len(result.Content) != 1 {
			t.Fatalf("unexpected response: %+v", result)
		}
		var textPayload map[string]any
		if text, ok := result.Content[0].(*sdk.TextContent); !ok ||
			json.Unmarshal([]byte(text.Text), &textPayload) != nil || !reflect.DeepEqual(textPayload, payload) {
			t.Fatalf("text response does not match structured response: %+v", result)
		}
		arguments["session_id"] = payload["session_id"]
	}
	result, err := client.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_ask", Arguments: map[string]any{
		"question": "example", "session_id": "session", "chat_id": "other",
	}})
	if (err == nil && !result.IsError) || calls != 2 {
		t.Fatalf("ask accepted a foreign chat_id: result=%+v calls=%d err=%v", result, calls, err)
	}
}

func TestPublishedMCPToolDescriptionUsesCurrentAssistant(t *testing.T) {
	for _, tc := range []struct {
		name        string
		description string
	}{
		{name: "with description", description: "覆盖梁山人物及原文"},
		{name: "without description", description: "  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(func(ctx context.Context, key string) (context.Context, error) {
				return permission.WithIdentity(ctx, key, "org"), nil
			},
				func() Connector { return nil }, Options{
					StreamableHTTP: true,
					JSONResponse:   true,
					PublishedAssistant: &PublishedAssistant{
						Name:        "水浒传",
						Description: tc.description,
						Ask: func(context.Context, PublishedAskRequest) (json.RawMessage, error) {
							return nil, fmt.Errorf("unexpected ask")
						},
					},
				})
			defer h.Close()
			server := httptest.NewServer(h)
			defer server.Close()
			client := clientSession(t, server.URL, "json", "alice")
			tools, err := client.ListTools(t.Context(), nil)
			if err != nil || len(tools.Tools) != 1 {
				t.Fatalf("tools=%+v err=%v", tools, err)
			}
			description := "向「水浒传」聊天助手提问，返回答案和可用的引文。"
			if scope := strings.TrimSpace(tc.description); scope != "" {
				description += "\n\n助手描述：" + scope
			}
			if tool := tools.Tools[0]; tool.Title != "水浒传问答" || !strings.HasPrefix(tool.Description, description+"\n\n传入 question 提问。") {
				t.Fatalf("unexpected tool metadata: %+v", tool)
			}
		})
	}
}

func TestCredential(t *testing.T) {
	for _, header := range []string{"Authorization", "api_key", "X-API-Key", "Api-Key"} {
		h := http.Header{}
		value := " secret "
		if header == "Authorization" {
			value = " bEaReR secret "
		}
		h.Set(header, value)
		if got := Credential(h); got != "secret" {
			t.Fatalf("%s=%q", header, got)
		}
	}
	if Credential(http.Header{"Authorization": []string{"Basic secret"}}) != "" {
		t.Fatal("accepted Basic")
	}
}
func TestConnectorPaginationAndNulls(t *testing.T) {
	var pages, sizes []int
	c := NewServiceConnector(func(_ context.Context, page, size int, _ string, _ bool) ([]map[string]any, int64, error) {
		pages = append(pages, page)
		sizes = append(sizes, size)
		return []map[string]any{{"id": fmt.Sprint(page)}}, 2, nil
	}, nil, nil, nil)
	text, err := c.ListDatasets(t.Context(), 1, -1, "create_time", true)
	if err != nil || !reflect.DeepEqual(pages, []int{1, 2}) || !strings.Contains(text, `"description":null`) {
		t.Fatalf("pages=%v text=%s err=%v", pages, text, err)
	}
	_, err = c.ListDatasets(t.Context(), 3, 1000, "create_time", true)
	if err != nil || sizes[len(sizes)-1] != 100 {
		t.Fatalf("cap: %v %v", sizes, err)
	}
}

func TestConcurrentTenantsAndSSEOwnership(t *testing.T) {
	h := NewHandler(func(ctx context.Context, key string) (context.Context, error) {
		if key == "alice-other" {
			return permission.WithIdentity(ctx, "alice", "other"), nil
		}
		if key != "alice" && key != "bob" {
			return nil, fmt.Errorf("denied")
		}
		return permission.WithIdentity(ctx, key, "org"), nil
	}, func() Connector {
		return NewServiceConnector(func(ctx context.Context, _, _ int, _ string, _ bool) ([]map[string]any, int64, error) {
			user := permission.UserIDFromContext(ctx)
			return []map[string]any{{"id": user}}, 1, nil
		}, func(context.Context, int, int, string, bool) ([]map[string]any, int64, error) {
			return nil, 0, nil
		}, nil, nil)
	}, Options{SSE: true, StreamableHTTP: true, JSONResponse: true})
	hs := httptest.NewServer(h)
	defer hs.Close()
	defer h.Close()
	for _, transport := range []string{"sse", "json"} {
		a := clientSession(t, hs.URL, transport, "alice")
		b := clientSession(t, hs.URL, transport, "bob")
		errs := make(chan error, 2)
		for i, ss := range []*sdk.ClientSession{a, b} {
			go func() {
				expected := []string{"alice", "bob"}[i]
				for range 5 {
					res, err := ss.CallTool(t.Context(), &sdk.CallToolParams{Name: "zs-rag_list_datasets"})
					if err != nil {
						errs <- err
						return
					}
					if res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, expected) {
						errs <- fmt.Errorf("identity leak: %v", res)
						return
					}
				}
				errs <- nil
			}()
		}
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		a.Close()
		b.Close()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", hs.URL+"/sse", nil)
	req.Header.Set("X-API-Key", "alice")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	var endpoint string
	for endpoint == "" {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(line, "data: ") {
			endpoint = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	for _, key := range []string{"bob", "invalid", "alice-other", "alice"} {
		request, _ := http.NewRequestWithContext(t.Context(), "POST", hs.URL+endpoint, strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
		request.Header.Set("Authorization", "Bearer "+key)
		request.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		want := map[string]int{"bob": 404, "invalid": 401, "alice-other": 404, "alice": 202}[key]
		if r.StatusCode != want {
			t.Fatalf("%s got %d want %d", key, r.StatusCode, want)
		}
	}
	h.Close()
	done := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, reader); done <- err }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not close SSE")
	}
}

func TestProtocolErrorsAndCancellation(t *testing.T) {
	started := make(chan context.Context, 1)
	h := NewHandler(func(ctx context.Context, key string) (context.Context, error) {
		return permission.WithIdentity(ctx, key, "org"), nil
	}, func() Connector {
		return NewServiceConnector(func(context.Context, int, int, string, bool) ([]map[string]any, int64, error) {
			return nil, 0, nil
		}, func(context.Context, int, int, string, bool) ([]map[string]any, int64, error) {
			return nil, 0, nil
		}, func(ctx context.Context, _ RetrievalRequest) (string, error) {
			started <- ctx
			<-ctx.Done()
			return "", ctx.Err()
		}, nil)
	}, Options{SSE: true, StreamableHTTP: true, JSONResponse: true})
	hs := httptest.NewServer(h)
	defer hs.Close()
	defer h.Close()
	for _, tc := range []struct {
		method, path, body, accept, content string
		status                              int
	}{
		{"GET", "/mcp", "", "application/json", "application/json", 405},
		{"DELETE", "/mcp", "", "application/json", "application/json", 405},
		{"POST", "/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, "application/json, text/event-stream", "application/json", 202},
		{"POST", "/mcp", `{`, "application/json, text/event-stream", "application/json", 400},
		{"POST", "/mcp", `{}`, "application/json, text/event-stream", "text/plain", 415},
	} {
		req, _ := http.NewRequest(tc.method, hs.URL+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer alice")
		req.Header.Set("Accept", tc.accept)
		req.Header.Set("Content-Type", tc.content)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tc.status {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, res.StatusCode, body)
		}
	}
	ss := clientSession(t, hs.URL, "json", "alice")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ss.CallTool(ctx, &sdk.CallToolParams{Name: "zs-rag_retrieval", Arguments: map[string]any{"question": "x"}})
	}()
	var callctx context.Context
	select {
	case callctx = <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("call did not start")
	}
	if deadline, ok := callctx.Deadline(); !ok || time.Until(deadline) > 60*time.Second {
		t.Fatal("missing tool deadline")
	}
	cancel()
	select {
	case <-callctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not reach service")
	}
	<-done
}

func TestTransportsRejectLoopbackDNSRebinding(t *testing.T) {
	for _, path := range []string{"/sse", "/messages/", "/mcp"} {
		for _, tc := range []struct {
			local, host string
			blocked     bool
		}{
			{"127.0.0.1", "attacker.example", true}, {"::1", "localhost.attacker.example", true},
			{"127.0.0.1", "localhost:9382", false}, {"::1", "[::1]:9382", false},
			{"127.0.0.1", "127.0.0.2:9382", false}, {"192.0.2.1", "mcp.example", false},
		} {
			t.Run(path+tc.local+tc.host, func(t *testing.T) {
				called := false
				h := NewHandler(func(context.Context, string) (context.Context, error) {
					called = true
					return nil, fmt.Errorf("no credentials")
				}, nil, Options{SSE: true, StreamableHTTP: true, JSONResponse: true})
				defer h.Close()
				r := httptest.NewRequest(http.MethodGet, "http://"+tc.host+path, nil)
				r.Header.Set("Origin", "http://"+tc.host)
				r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP(tc.local), Port: 9382}))
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				want := http.StatusUnauthorized
				if tc.blocked {
					want = http.StatusForbidden
				}
				if w.Code != want || called == tc.blocked {
					t.Fatalf("status=%d authorization called=%v; want status=%d", w.Code, called, want)
				}
			})
		}
	}
}

func BenchmarkMCPLoopbackRequest(b *testing.B) {
	h := NewHandler(func(ctx context.Context, _ string) (context.Context, error) {
		return permission.WithIdentity(ctx, "user", "org"), nil
	}, nil, Options{SSE: true, StreamableHTTP: true, JSONResponse: true})
	defer h.Close()
	r := httptest.NewRequest(http.MethodGet, "http://localhost/unknown", nil)
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9382}))
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
}
