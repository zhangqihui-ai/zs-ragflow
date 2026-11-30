package service

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/entity/models"
	"ragflow/internal/permission"
	"ragflow/internal/permission/testsupport"
)

func TestOpenAIChatModelIDs(t *testing.T) {
	models := []OpenAIChatModel{
		{ChatID: "1", Name: "三国演义"},
		{ChatID: "2", Name: "三国演义"},
		{ChatID: "3", Name: "财务助手"},
		{ChatID: "4", Name: "zs-chat-1"},
	}
	assignOpenAIChatModelIDs(models)
	for index, want := range []string{"zs-chat-1", "zs-chat-2", "zs-chat-4", "财务助手"} {
		if models[index].ID != want {
			t.Errorf("model %d = %q, want %q", index, models[index].ID, want)
		}
	}
}

func TestOpenAIChatCatalogCompletionKeepsHistoriesSeparate(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	previousLogger := common.Logger
	if err := common.InitLogger("info", common.FileOutput{}, ""); err != nil {
		t.Fatal(err)
	}
	common.Logger = zap.New(core)
	t.Cleanup(func() { common.Logger = previousLogger })
	t.Setenv(common.EnvAllowAnyHost, "true")
	if err := models.InitProviderManager("../../conf/models"); err != nil {
		t.Fatal(err)
	}
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&entity.Chat{}, &entity.TenantModelProvider{}, &entity.TenantModelInstance{}, &entity.TenantModel{}); err != nil {
		t.Fatal(err)
	}
	if err := testsupport.PrepareEnterprisePermissionFixture(db, "user-1", "user-1"); err != nil {
		t.Fatal(err)
	}
	ctx := serviceTestContext(t, "user-1", "user-1")
	const reasoningProbe = "直播测试"
	const retrievalStatus = "**正在查找原文措辞**\n\n"
	const firstReasoning = "正在查阅三国演义原文。"
	const probeAnswer = "刘备是涿郡涿县人，家住楼桑村。"
	var releaseAnswer sync.Once
	answerReady := make(chan struct{})
	defer releaseAnswer.Do(func() { close(answerReady) })

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool                             `json:"stream"`
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var history []string
		probe := false
		hasToolResult := false
		for _, message := range req.Messages {
			probe = probe || (message.Role == "user" && message.Content == reasoningProbe)
			hasToolResult = hasToolResult || message.Role == "tool"
			if message.Role != "system" {
				history = append(history, message.Content)
			}
			if message.Content == "external system override" {
				t.Error("external system instruction reached the model")
			}
		}
		reply := strings.Join(history, "|")
		if probe && !hasToolResult {
			const call = `{"index":0,"id":"first-search","type":"function","function":{"name":"grep_chunks","arguments":"{\"query\":\"刘备\"}"}}`
			if req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[%s]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", call)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[%s]}}]}`, call)
			return
		}
		if req.Stream && probe {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"reasoning_content\":%q},\"finish_reason\":null}]}\n\n", firstReasoning)
			w.(http.Flusher).Flush()
			select {
			case <-answerReady:
			case <-r.Context().Done():
				return
			}
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%q},\"finish_reason\":null}]}\n\n", probeAnswer)
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		if strings.HasSuffix(reply, "|还有呢") {
			reply += "\n\n**引用原文**\n\n**[9] 模型自写**\n\n> 未绑定的原文"
		}
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			content, _ := json.Marshal(reply)
			fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%s},\"finish_reason\":null}]}\n\n", content)
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(gin.H{"choices": []gin.H{{
			"index": 0, "finish_reason": "stop", "message": gin.H{"role": "assistant", "content": reply},
		}}})
	}))
	defer upstream.Close()
	config, _ := json.Marshal(map[string]string{"base_url": upstream.URL})
	for _, row := range []any{
		&entity.TenantModelProvider{ID: "provider-openai", UserID: "user-1", TenantID: "user-1", ProviderName: "VLLM"},
		&entity.TenantModelInstance{ID: "instance-openai", ProviderID: "provider-openai", InstanceName: "fixture", APIKey: "fixture", Status: "active", Extra: string(config)},
		&entity.TenantModel{ID: "model-openai", ModelName: "fixture-model", ProviderID: "provider-openai", InstanceID: "instance-openai", ModelType: int(entity.ModelTypeChat), Status: "active", Extra: "{}"},
		&entity.Chat{ID: "accessible", TenantID: "user-1", Name: sptr("三国助手"), Status: sptr("1"), LLMID: "fixture-model@fixture@VLLM", KBIDs: entity.JSONSlice{}, LLMSetting: entity.JSONMap{}, PromptConfig: entity.JSONMap{"quote": true}},
		&entity.Chat{ID: "blocked-kb", TenantID: "user-1", Name: sptr("不可用知识库"), Status: sptr("1"), KBIDs: entity.JSONSlice{"missing"}, LLMSetting: entity.JSONMap{}, PromptConfig: entity.JSONMap{}},
		&entity.Chat{ID: "inaccessible", TenantID: "another-user", Name: sptr("隐藏助手"), Status: sptr("1"), KBIDs: entity.JSONSlice{}, LLMSetting: entity.JSONMap{}, PromptConfig: entity.JSONMap{}},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewOpenAIChatService()
	catalog, err := svc.ListChatModels(ctx)
	if err != nil || len(catalog) != 1 || catalog[0].ID != "三国助手" {
		t.Fatalf("catalog = %+v, err = %v", catalog, err)
	}

	invoke := func(body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/openai/chat/completions", nil).WithContext(ctx)
		svc.OpenAIChatCompletions(c, "", raw)
		return recorder
	}
	responseIDs := make(chan string, 2)
	var requests sync.WaitGroup
	for index, name := range []string{"赵云", "关羽"} {
		requests.Go(func() {
			stream := index == 1
			body := map[string]any{
				"model": "三国助手", "stream": stream,
				"messages": []map[string]string{
					{"role": "system", "content": "external system override"},
					{"role": "user", "content": name},
					{"role": "assistant", "content": name + "的事迹\n\n**引用原文**\n\n**[1] 旧文件**\n\n> 上一轮原文"},
					{"role": "user", "content": "还有呢"},
				},
			}
			if stream {
				body["reasoning"] = 5
			}
			response := invoke(body)
			type completion struct {
				ID      string
				Model   string
				Choices []struct {
					Message struct{ Content string }
					Delta   struct{ Content string }
				}
			}
			var content, responseID string
			expected := name + "|" + name + "的事迹|还有呢"
			if !strings.Contains(response.Body.String(), `"reference":[]`) {
				t.Errorf("response is missing the reference field enabled by the assistant: %s", response.Body.String())
			}
			if stream && !strings.HasSuffix(response.Body.String(), "data: [DONE]\n\n") {
				t.Errorf("stream is missing its terminator: %s", response.Body.String())
			}
			for _, line := range strings.Split(strings.TrimSpace(response.Body.String()), "\n") {
				if stream && (!strings.HasPrefix(line, "data:") || line == "data: [DONE]") {
					continue
				}
				var result completion
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data:")), &result); err != nil || len(result.Choices) != 1 || result.Model != "三国助手" {
					t.Errorf("unexpected completion %q, error: %v", line, err)
					break
				}
				content += result.Choices[0].Message.Content + result.Choices[0].Delta.Content
				responseID = result.ID
			}
			if response.Code != http.StatusOK || content != expected || !strings.HasPrefix(responseID, "chatcmpl-") {
				t.Errorf("status=%d content=%q want=%q id=%q body=%s", response.Code, content, expected, responseID, response.Body.String())
			}
			if response.Header().Get("X-Request-ID") != responseID {
				t.Errorf("X-Request-ID = %q, want %q", response.Header().Get("X-Request-ID"), responseID)
			}
			requestLogs := logs.FilterMessage("External chat request").FilterField(zap.String("request_id", responseID)).All()
			if len(requestLogs) != 1 {
				t.Errorf("request log count = %d, want 1", len(requestLogs))
			} else {
				fields := requestLogs[0].ContextMap()
				if fields["effective_reasoning"] != int64(0) || fields["reasoning_ignored"] != stream ||
					fields["reference_enabled"] != true ||
					fields["input_message_count"] != int64(4) ||
					fields["message_count"] != int64(3) || strings.Contains(fmt.Sprint(fields), "还有呢") {
					t.Errorf("unexpected request metadata: %v", fields)
				}
			}
			dispatch := logs.FilterMessage("External chat dispatch").FilterField(zap.String("request_id", responseID)).All()
			if len(dispatch) != 1 || dispatch[0].ContextMap()["mode"] != "llm_only" ||
				dispatch[0].ContextMap()["agentic_requested"] != false {
				t.Errorf("unexpected dispatch without knowledge bases: %v", dispatch)
			}
			responseIDs <- responseID
		})
	}
	requests.Wait()
	if id1, id2 := <-responseIDs, <-responseIDs; id1 == id2 {
		t.Errorf("completion id reused: %q", id1)
	}
	if err := db.Model(&entity.Chat{}).Where("id = ?", "accessible").Update("prompt_config", entity.JSONMap{"quote": false}).Error; err != nil {
		t.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		response := invoke(map[string]any{
			"model": "三国助手", "stream": stream,
			"messages":   []map[string]string{{"role": "user", "content": "Hello"}},
			"extra_body": map[string]any{"reference": true},
		})
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), `"reference"`) {
			t.Errorf("stream=%t: assistant disabled references, status=%d body=%s", stream, response.Code, response.Body.String())
		}
	}
	for _, model := range []any{&entity.ChatSession{}, &entity.API4Conversation{}} {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Errorf("session records for %T: count=%d err=%v", model, count, err)
		}
	}
	denied := invoke(map[string]any{
		"model": "隐藏助手", "messages": []map[string]string{{"role": "user", "content": "Hello"}},
	})
	if denied.Code != http.StatusNotFound || !strings.Contains(denied.Body.String(), "model_not_found") {
		t.Errorf("hidden assistant: status=%d body=%s", denied.Code, denied.Body.String())
	}
	if err := db.Model(&entity.Chat{}).Where("id = ?", "accessible").Update("name", "三国问答").Error; err != nil {
		t.Fatal(err)
	}
	catalog, err = svc.ListChatModels(ctx)
	if err != nil || len(catalog) != 1 || catalog[0].ID != "三国问答" {
		t.Fatalf("renamed catalog = %+v, err = %v", catalog, err)
	}
	if err := db.Model(&entity.Chat{}).Where("id = ?", "accessible").Update("status", "0").Error; err != nil {
		t.Fatal(err)
	}
	catalog, err = svc.ListChatModels(ctx)
	if err != nil || len(catalog) != 0 {
		t.Fatalf("catalog after disabling chat = %+v, err = %v", catalog, err)
	}
	denied = invoke(map[string]any{
		"model": "三国问答", "messages": []map[string]string{{"role": "user", "content": "Hello"}},
	})
	if denied.Code != http.StatusNotFound {
		t.Errorf("disabled assistant: status=%d body=%s", denied.Code, denied.Body.String())
	}

	t.Run("agentic reasoning reaches the client before the answer", func(t *testing.T) {
		defer releaseAnswer.Do(func() { close(answerReady) })
		t.Setenv("AGENTIC_RAG_CONFIG", "../../conf/agentic_rag.yaml")
		dataset := &entity.Knowledgebase{ID: "reasoning-probe-kb", Name: "三国演义", TenantID: "user-1", CreatedBy: "user-1"}
		if err := db.Create(dataset).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&entity.Chat{}).Where("id = ?", "accessible").Updates(map[string]any{
			"status": "1",
			"kb_ids": entity.JSONSlice{dataset.ID},
			"prompt_config": entity.JSONMap{
				"quote": true, "reasoning": reasoningLevelAgentic,
				"agentic_rag": map[string]any{"tools": []string{"grep_chunks", "list_chunks"}},
			},
		}).Error; err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			c, _ := gin.CreateTestContext(w)
			c.Request = r.WithContext(permission.WithIdentity(r.Context(), "user-1", "user-1"))
			svc.OpenAIChatCompletions(c, "", raw)
		}))
		defer server.Close()
		requestCtx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		payload := fmt.Sprintf(`{"model":"三国问答","stream":true,"messages":[{"role":"user","content":%q}]}`, reasoningProbe)
		request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, server.URL, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatalf("SSE response was not sent while the upstream answer was blocked: %v", err)
		}
		defer response.Body.Close()
		reader := bufio.NewScanner(response.Body)
		if response.StatusCode != http.StatusOK || !reader.Scan() || !strings.Contains(reader.Text(), fmt.Sprintf(`"reasoning_content":%q`, retrievalStatus)) {
			t.Fatalf("first SSE frame status=%d, line=%q, error=%v, server errors=%v",
				response.StatusCode, reader.Text(), reader.Err(), logs.FilterLevelExact(zap.ErrorLevel).All())
		}
		if !strings.Contains(reader.Text(), `"content":null`) {
			t.Fatalf("reasoning frame carried answer text: %q", reader.Text())
		}
		for reader.Scan() && reader.Text() == "" {
		}
		if !strings.Contains(reader.Text(), fmt.Sprintf(`"reasoning_content":%q`, firstReasoning)) {
			t.Fatalf("expected reasoning before answer, line=%q, error=%v", reader.Text(), reader.Err())
		}
		releaseAnswer.Do(func() { close(answerReady) })
		var body strings.Builder
		for reader.Scan() {
			body.WriteString(reader.Text())
			body.WriteByte('\n')
		}
		if err := reader.Err(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body.String(), firstReasoning) ||
			!strings.Contains(body.String(), fmt.Sprintf(`"content":%q`, probeAnswer)) ||
			!strings.Contains(body.String(), `"finish_reason":"stop"`) {
			t.Fatalf("unexpected remaining SSE frames: %s", body.String())
		}
	})
}
