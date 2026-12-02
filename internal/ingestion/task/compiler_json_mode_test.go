package task

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"ragflow/internal/entity/models"
	kc "ragflow/internal/ingestion/component/knowledge_compiler/common"
)

func TestCompilerJSONModeNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		rejected   map[string]int
		wantMode   string
		wantProbes int
		wantCalls  int
	}{
		{name: "strict", wantMode: compilerSchemaMode, wantProbes: 1, wantCalls: 2},
		{name: "json object", rejected: map[string]int{compilerSchemaMode: 400}, wantMode: compilerObjectMode, wantProbes: 2, wantCalls: 2},
		{name: "prompt", rejected: map[string]int{compilerSchemaMode: 400, compilerObjectMode: 422}, wantMode: compilerPromptMode, wantProbes: 2, wantCalls: 2},
		{name: "rate limited", rejected: map[string]int{compilerSchemaMode: 429}, wantProbes: 1},
		{name: "schema rejected for this stage", rejected: map[string]int{"stage_schema": 422}, wantMode: compilerObjectMode, wantProbes: 2, wantCalls: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			probes := 0
			var modes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					ResponseFormat struct {
						Type       string `json:"type"`
						JSONSchema struct {
							Name   string `json:"name"`
							Strict bool   `json:"strict"`
						} `json:"json_schema"`
					} `json:"response_format"`
					Messages []models.Message `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Errorf("decode request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				mode := payload.ResponseFormat.Type
				if mode == "" {
					mode = compilerPromptMode
				}
				probe := len(payload.Messages) == 1
				mu.Lock()
				if probe {
					probes++
				} else {
					modes = append(modes, mode)
				}
				mu.Unlock()
				if mode == compilerSchemaMode && !payload.ResponseFormat.JSONSchema.Strict {
					t.Error("request did not enable strict schema")
				}
				status := tc.rejected[mode]
				if !probe && mode == compilerSchemaMode && tc.rejected["stage_schema"] != 0 {
					status = tc.rejected["stage_schema"]
				}
				if status != 0 {
					w.WriteHeader(status)
					fmt.Fprintf(w, `{"error":{"message":"response_format %s unsupported"}}`, mode)
					return
				}
				content := `{"items":[]}`
				if probe && mode == compilerSchemaMode {
					content = `{"probe":"schema_ok_7f3"}`
				}
				fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, content)
			}))
			defer server.Close()
			name := "test-model"
			model := models.NewChatModel(models.NewOpenAIAPICompatibleModel(nil, models.URLSuffix{Chat: "/chat/completions"}), &name, &models.APIConfig{BaseURL: &server.URL})
			output, err := kc.NewJSONOutput("graph_entities", kc.ObjectSchema(map[string]any{
				"items": kc.ArraySchema(map[string]any{"type": "string"}),
			}))
			if err != nil {
				t.Fatal(err)
			}
			var cache compilerJSONCache
			messages := []models.Message{{Role: "system", Content: "Extract JSON."}, {Role: "user", Content: "document"}}
			calls := 2
			if tc.wantMode == "" {
				calls = 1
			}
			call := func() {
				resp, err := cache.chat(t.Context(), "tenant", model, messages, models.ChatConfig{}, output)
				if tc.wantMode == "" {
					if err == nil {
						t.Error("rate limit was treated as an unsupported format")
					}
				} else if err != nil || resp == nil || resp.FinishReason != "stop" {
					t.Errorf("response = %#v, err = %v", resp, err)
				}
			}
			if tc.name == "strict" {
				var workers sync.WaitGroup
				for range calls {
					workers.Go(call)
				}
				workers.Wait()
			} else {
				for range calls {
					call()
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if probes != tc.wantProbes || len(modes) != tc.wantCalls {
				t.Fatalf("probes = %d, modes = %v, want %d probes and %d calls", probes, modes, tc.wantProbes, tc.wantCalls)
			}
			if len(modes) > 0 && modes[len(modes)-1] != tc.wantMode {
				t.Fatalf("last request mode = %s, want %s", modes[len(modes)-1], tc.wantMode)
			}
		})
	}
}
