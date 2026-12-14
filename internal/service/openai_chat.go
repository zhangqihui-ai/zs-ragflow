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

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"
	"ragflow/internal/tokenizer"

	"github.com/gin-gonic/gin"

	"go.uber.org/zap"
)

type OpenAIRequest struct {
	ChatID string
	Model  string
	// Chat is the loaded chat entity, mutated in place by MergeGenerationConfig.
	Chat *entity.Chat
	// Messages are pre-normalized: system messages removed, leading assistant
	// removed, content coerced to string (vision parts dropped).
	Messages           []map[string]interface{}
	Stream             bool
	NeedReference      bool
	IncludeRefMetadata bool
	MetadataFields     []string
	MetadataCondition  map[string]interface{}
	// Internet not plumbed — matches Python's openai_api.py behavior.
	GenerationConfig map[string]interface{}
}

// FormattedChunk is a normalized chunk matching Python's chunks_format output.
type FormattedChunk struct {
	ID               string      `json:"id"`
	Content          string      `json:"content"`
	DocumentID       string      `json:"document_id"`
	DocumentName     string      `json:"document_name"`
	DatasetID        string      `json:"dataset_id"`
	ImageID          string      `json:"image_id"`
	Positions        interface{} `json:"positions"`
	URL              interface{} `json:"url"`
	ChunkURL         string      `json:"chunk_url,omitempty"`
	Similarity       interface{} `json:"similarity"`
	VectorSimilarity interface{} `json:"vector_similarity"`
	TermSimilarity   interface{} `json:"term_similarity"`
	RowID            interface{} `json:"row_id"`
	DocType          interface{} `json:"doc_type"`
	DocumentMetadata interface{} `json:"document_metadata"`
	WikiPages        interface{} `json:"wiki_pages,omitempty"`
	GraphRelations   interface{} `json:"graph_relations,omitempty"`
}

// OpenAICompletionResponse is the non-streaming response payload.
// The reasoning_tokens quirk (openai_api.py:348-352) lives in the c.JSON call.
type OpenAICompletionResponse struct {
	Model            string
	Content          string
	Reasoning        string
	Reference        []FormattedChunk
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Created          *int64
}

const (
	openAIReferenceAppendixConfigKey = "openai_reference_appendix"
	openAIReasoningConfigKey         = "openai_return_reasoning"
)

func isOpenAIShareOptionEnabled(promptConfig entity.JSONMap, key string) bool {
	value, exists := promptConfig[key]
	return !exists || value == true
}

// OpenAIStreamEventKind discriminates stream events.
type OpenAIStreamEventKind int

const (
	OpenAIEventContent   OpenAIStreamEventKind = iota // delta.content
	OpenAIEventReasoning                              // delta.reasoning_content
	OpenAIEventFinal                                  // trailing chunk
	OpenAIEventError                                  // in-band error
	OpenAIEventFailure                                // OpenAI error envelope
)

// OpenAIStreamEvent is yielded by the event-translator inside OpenAIChatCompletions.
type OpenAIStreamEvent struct {
	Kind             OpenAIStreamEventKind
	Delta            string // for Content / Reasoning
	FinalAnswer      string // for Final
	FinalReference   []FormattedChunk
	Error            string // for Error
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// OpenAIChatService implements the /api/v1/openai/<chat_id>/chat/completions route.
// It composes ChatPipelineService for the shared RAG pipeline (AsyncChat) while
// keeping handler-level concerns (message filtering, generation config merge,
// reference metadata enrichment) on the service itself.
type OpenAIChatService struct {
	chatSvc  *ChatService
	pipeline *ChatPipelineService
}

type externalChatRequestKey struct{}

func externalChatRequestID(ctx context.Context) string {
	id, _ := ctx.Value(externalChatRequestKey{}).(string)
	return id
}

func NewOpenAIChatService() *OpenAIChatService {
	return &OpenAIChatService{
		chatSvc:  NewChatService(),
		pipeline: NewChatPipelineService(),
	}
}

// OpenAIChatRequest mirrors the OpenAI Chat Completions request body.
// `stop` and `user` are omitted intentionally — JSON unmarshal silently drops them.
type OpenAIChatRequest struct {
	Question  string                   `json:"question,omitempty"`
	Query     string                   `json:"query,omitempty"`
	Model     string                   `json:"model"`
	Messages  []map[string]interface{} `json:"messages"`
	Stream    *bool                    `json:"stream,omitempty"`
	ExtraBody interface{}              `json:"extra_body,omitempty"`
	Reasoning interface{}              `json:"reasoning,omitempty"`

	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"top_p,omitempty"`
	FrequencyPenalty *float64 `json:"frequency_penalty,omitempty"`
	PresencePenalty  *float64 `json:"presence_penalty,omitempty"`
	MaxTokens        *int     `json:"max_tokens,omitempty"`
}

func (s *OpenAIChatService) OpenAIChatCompletions(c *gin.Context, chatID string, bodyBytes []byte) {
	byName := chatID == ""
	var requestID string
	if byName {
		requestID = "chatcmpl-" + common.GenerateUUID()
		c.Header("X-Request-ID", requestID)
		startedAt := time.Now()
		defer func() {
			common.InfoCtx(c.Request.Context(), "External chat request finished",
				zap.String("request_id", requestID),
				zap.Int("http_status", c.Writer.Status()),
				zap.Int64("elapsed_ms", time.Since(startedAt).Milliseconds()),
			)
		}()
	}
	writeArgError := func(message string) {
		if byName {
			WriteOpenAIError(c, http.StatusBadRequest, message, "invalid_request")
			return
		}
		s.writeArgError(c, message)
	}
	writeDataError := func(message string) {
		if byName {
			WriteOpenAIError(c, http.StatusBadGateway, "The chat assistant could not complete the request.", "completion_failed")
			return
		}
		s.writeDataError(c, message)
	}
	writePermissionError := func(err error) {
		if byName {
			if !permissionresponse.IsPermissionError(err) {
				common.ErrorCtx(c.Request.Context(), "OpenAI chat authorization failed", err)
				WriteOpenAIError(c, http.StatusInternalServerError, "Could not load chat assistant.", "internal_error")
				return
			}
			WriteOpenAIError(c, http.StatusNotFound, "Chat assistant not found.", "model_not_found")
			return
		}
		code, permissionErr := permissionresponse.NormalizeHidden(err)
		common.RespondError(c, code, permissionErr.Error())
	}
	var req OpenAIChatRequest
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		writeArgError(err.Error())
		return
	}
	inputMessageCount := len(req.Messages)
	question, err := ResolveCompletionQuestion(req.Question, req.Query, req.Messages)
	if err != nil {
		if byName {
			writeArgError(err.Error())
		} else {
			writeDataError(err.Error())
		}
		return
	}
	if !byName && (req.Question != "" || req.Query != "") {
		req.Messages = []map[string]interface{}{{"role": "user", "content": question}}
	}
	if !byName && len(req.Messages) > 0 {
		req.Messages = req.Messages[len(req.Messages)-1:]
	}
	writeValidationError := writeDataError
	if byName {
		writeValidationError = writeArgError
		if strings.TrimSpace(req.Model) == "" {
			writeArgError("model is required")
			return
		}
		if req.Question != "" || req.Query != "" {
			writeArgError("Send the conversation in messages.")
			return
		}
		if err := validateUserMessageContent(req.Messages); err != nil {
			writeArgError(err.Error())
			return
		}
		messages := make([]map[string]interface{}, 0, len(req.Messages))
		for _, message := range req.Messages {
			switch message["role"] {
			case "user", "assistant":
				messages = append(messages, map[string]interface{}{
					"role": message["role"], "content": message["content"],
				})
			case "system", "developer":
				// The assistant supplies its own instructions.
			default:
				writeArgError("Only user, assistant, system and developer messages are supported.")
				return
			}
		}
		req.Messages = messages
	}

	normalizedMessages, err := normalizeOpenAIMessages(req.Messages)
	if err != nil {
		writeValidationError(err.Error())
		return
	}
	if len(normalizedMessages) == 0 {
		writeValidationError("You have to provide messages.")
		return
	}
	if req.MaxTokens != nil && *req.MaxTokens <= 0 {
		writeArgError("`max_tokens` must be greater than 0.")
		return
	}

	lastRole, _ := normalizedMessages[len(normalizedMessages)-1]["role"].(string)
	if lastRole != "user" {
		writeValidationError("The last content of this conversation is not from user.")
		return
	}

	if req.ExtraBody != nil {
		if _, ok := req.ExtraBody.(map[string]interface{}); !ok {
			writeValidationError("extra_body must be an object.")
			return
		}
	}

	needReference := false
	includeRefMetadata := false
	var metadataFields []string
	var metadataCondition map[string]interface{}
	if eb, ok := req.ExtraBody.(map[string]interface{}); ok {
		if v, hasRef := eb["reference"].(bool); !byName && hasRef {
			needReference = v
		}
		rawRM, hasRM := eb["reference_metadata"]
		if hasRM && rawRM != nil {
			rm, ok := rawRM.(map[string]interface{})
			if !ok {
				writeValidationError("reference_metadata must be an object.")
				return
			}
			if inc, hasInc := rm["include"].(bool); hasInc {
				includeRefMetadata = inc
			}
			if rawFields, hasFields := rm["fields"]; hasFields && rawFields != nil {
				rawArr, rawOK := rawFields.([]interface{})
				if !rawOK {
					writeValidationError("reference_metadata.fields must be an array.")
					return
				}
				if len(rawArr) == 0 {
					metadataFields = []string{}
				} else {
					for _, f := range rawArr {
						str, ok := f.(string)
						if !ok {
							writeValidationError("reference_metadata.fields must be an array.")
							return
						}
						metadataFields = append(metadataFields, str)
					}
				}
			}
		}
		if mc, hasMC := eb["metadata_condition"]; hasMC && mc != nil {
			mcMap, isObj := mc.(map[string]interface{})
			if !isObj {
				writeValidationError("metadata_condition must be an object.")
				return
			}
			if len(mcMap) > 0 {
				metadataCondition = mcMap
			}
		}
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	operation := permission.OperationRead
	if byName {
		operation = permission.OperationRun
		models, err := s.ListChatModels(ctx)
		if err != nil {
			common.ErrorCtx(ctx, "load OpenAI chat catalog", err)
			WriteOpenAIError(c, http.StatusInternalServerError, "Could not load chat assistants.", "internal_error")
			return
		}
		for _, model := range models {
			if model.ID == req.Model {
				chatID = model.ChatID
				break
			}
		}
		if chatID == "" {
			writePermissionError(permission.ErrResourceNotFound)
			return
		}
	}
	common.Info("OpenAIChatCompletions started", zap.String("chat_id", chatID))
	dialogResp, err := s.chatSvc.getChat(ctx, chatID, operation)
	if err != nil {
		if byName && dao.IsNotFoundErr(err) {
			writePermissionError(permission.ErrResourceNotFound)
			return
		}
		if byName || permissionresponse.IsPermissionError(err) {
			writePermissionError(err)
			return
		}
		writeDataError(err.Error())
		return
	}
	dialog := dialogResp.Chat
	if err := validateChatDatasetAccess(ctx, dialog.KBIDs); err != nil {
		writePermissionError(err)
		return
	}
	if byName {
		needReference = quoteEnabled(nil, dialog.PromptConfig)
	}
	appendReferences := byName && needReference && isOpenAIShareOptionEnabled(dialog.PromptConfig, openAIReferenceAppendixConfigKey)
	var citationBaseURL *url.URL
	if byName && needReference {
		citationBaseURL = parseCitationBaseURL(os.Getenv("RAGFLOW_PUBLIC_BASE_URL"))
	}
	resolvedModel := req.Model
	if !byName && req.Model == "model" {
		resolvedModel = dialog.LLMID
		if resolvedModel == "" {
			resolvedModel = "model"
		}
	}
	if !byName && req.Model != "model" {
		if _, mErr := s.pipeline.ModelFactory.ResolveInfo(permission.WithTenantID(ctx, dialog.TenantID), entity.ModelTypeChat, resolvedModel); mErr != nil {
			writeArgError(fmt.Sprintf("`llm_id` %s doesn't exist", req.Model))
			return
		}
		dialog.LLMID = resolvedModel
	}

	genCfg := extractGenerationConfig(&req)

	s.MergeGenerationConfig(dialog, genCfg)

	stream := req.Stream != nil && *req.Stream
	openaiReq := &OpenAIRequest{
		ChatID:             chatID,
		Model:              resolvedModel,
		Chat:               dialog,
		Messages:           normalizedMessages,
		Stream:             stream,
		NeedReference:      needReference,
		IncludeRefMetadata: includeRefMetadata,
		MetadataFields:     metadataFields,
		MetadataCondition:  metadataCondition,
		GenerationConfig:   genCfg,
	}

	completionID := fmt.Sprintf("chatcmpl-%s", openaiReq.ChatID)
	if byName {
		completionID = requestID
	}

	traceModel := openaiReq.Model
	if byName {
		traceModel = dialog.LLMID
	}
	lfClient := LangfuseClientFromTenant(ctx, dialog.TenantID, openaiReq.ChatID, traceModel)
	if lfClient != nil {
		ctx = context.WithValue(ctx, langfuseCtxKey, lfClient)
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_ = lfClient.Shutdown(shutdownCtx)
		}()
	}

	filteredMessages := s.filterMessages(openaiReq.Messages)
	if byName {
		// External clients can send the rendered appendix back as assistant history.
		for i, message := range filteredMessages {
			if message["role"] != "assistant" {
				continue
			}
			content, _ := message["content"].(string)
			if clean := stripOpenAIReferenceAppendix(content); clean != content {
				filteredMessages[i] = maps.Clone(message)
				filteredMessages[i]["content"] = clean
			}
		}
	}

	var docIDsStr string
	if openaiReq.MetadataCondition != nil {
		common.Debug("metadata_condition filter started",
			zap.Any("condition", openaiReq.MetadataCondition))
		kbIDs := make([]string, 0, len(dialog.KBIDs))
		for _, raw := range dialog.KBIDs {
			if id, ok := raw.(string); ok && id != "" {
				kbIDs = append(kbIDs, id)
			}
		}
		metas, mdErr := s.pipeline.MetadataSvc.GetFlattedMetaByKBs(ctx, kbIDs)
		if mdErr != nil {
			writeDataError(fmt.Errorf("metadata_condition: load metadata: %w", mdErr).Error())
			return
		}
		docIDsStr = MetadataConditionToDocIDs(metas, openaiReq.MetadataCondition)
		common.Debug("metadata_condition filter ended", zap.String("doc_ids", docIDsStr))
	}

	common.Debug("OpenAI chat config resolved",
		zap.String("tenant_id", dialog.TenantID),
		zap.String("dialog_id", dialog.ID),
		zap.String("llm_id", dialog.LLMID),
		zap.Any("llm_setting", dialog.LLMSetting),
		zap.Any("request_generation_config", openaiReq.GenerationConfig),
		zap.String("doc_ids", docIDsStr))

	promptTokens := 0
	if lastMsg := filteredMessages[len(filteredMessages)-1]; lastMsg != nil {
		if content, ok := lastMsg["content"].(string); ok {
			promptTokens = tokenizer.NumTokensFromString(content)
		}
	}

	chatKwargs := openAIChatKwargs(needReference, docIDsStr)
	effectiveReasoning := resolveReasoningLevel(chatKwargs, dialog.PromptConfig)
	if byName {
		ctx = context.WithValue(ctx, externalChatRequestKey{}, requestID)
		requestedReasoning, validReasoning := asInt64(req.Reasoning)
		reasoningSource := "default"
		if _, valid := asInt64(dialog.PromptConfig["reasoning"]); valid {
			reasoningSource = "assistant"
		}
		common.InfoCtx(ctx, "External chat request",
			zap.String("request_id", requestID),
			zap.String("chat_id", chatID),
			zap.String("model", req.Model),
			zap.String("llm_id", dialog.LLMID),
			zap.Int("input_message_count", inputMessageCount),
			zap.Int("message_count", len(filteredMessages)),
			zap.Bool("stream", stream),
			zap.Bool("reference_enabled", needReference),
			zap.Bool("reasoning_provided", req.Reasoning != nil),
			zap.Bool("reasoning_valid", validReasoning),
			zap.Int64("requested_reasoning", requestedReasoning),
			zap.Bool("reasoning_ignored", req.Reasoning != nil),
			zap.Int("effective_reasoning", effectiveReasoning),
			zap.String("reasoning_source", reasoningSource),
		)
		promptTokens = 0
		for _, message := range filteredMessages {
			if content, ok := message["content"].(string); ok {
				promptTokens += tokenizer.NumTokensFromString(content)
			}
		}
	}
	asyncResults, asyncErr := s.pipeline.AsyncChat(ctx, dialog, filteredMessages, openaiReq.Stream, chatKwargs)
	if asyncErr != nil {
		if byName && permissionresponse.IsPermissionError(asyncErr) {
			writePermissionError(asyncErr)
		} else {
			writeDataError(asyncErr.Error())
		}
		return
	}

	if stream {
		// Standard clients append delta.content and cannot replace it after
		// citation renumbering or Agentic synthesis.
		deferContent := byName && (needReference || effectiveReasoning == reasoningLevelAgentic)
		events := make(chan OpenAIStreamEvent, 16)
		completed := make(chan bool, 1)
		go func() {
			defer close(events)

			sendEvent := func(ev OpenAIStreamEvent) bool {
				if ctx.Err() != nil {
					return false
				}
				select {
				case events <- ev:
					return true
				case <-ctx.Done():
					return false
				}
			}

			defer func() {
				if r := recover(); r != nil {
					common.Warn("OpenAI streaming goroutine panic", zap.Any("recover", r))
					if byName {
						_ = sendEvent(OpenAIStreamEvent{Kind: OpenAIEventFailure})
					} else {
						_ = sendEvent(OpenAIStreamEvent{Kind: OpenAIEventError, Error: fmt.Sprintf("internal error: %v", r)})
					}
				}
			}()

			var (
				fullContent    string
				reasoningText  strings.Builder
				completionTok  int
				deltaCount     int
				finalReference []FormattedChunk
				lastResult     AsyncChatResult
				thinking       bool
			)

			for result := range asyncResults {
				if ctx.Err() != nil {
					return
				}
				lastResult = result

				// Think markers only toggle routing state — Python never emits
				// "<think>"/"</think>" as content — but the result carrying a
				// marker can also carry the first delta of the text it delimits
				// (the first content delta after a think block IS the EndToThink
				// result). The event must therefore fall through to the emission
				// below instead of being dropped: dropping it loses that text,
				// which is what left an answer opening mid-sentence.

				if result.Final {
					finalContent := strings.TrimSpace(result.Answer)
					if byName && strings.HasPrefix(finalContent, "**ERROR**") {
						_ = sendEvent(OpenAIStreamEvent{Kind: OpenAIEventFailure})
						return
					}
					if result.AnswerIsAuthoritative || appendReferences {
						finalContent = strings.TrimSpace(ExtractVisibleAnswer(result.Answer))
					}
					if byName {
						if finalContent == "" {
							finalContent = strings.TrimSpace(fullContent)
						}
					}
					finalReference = []FormattedChunk{}
					if ref, ok := result.Reference["chunks"]; ok {
						if chunks, ok := ref.([]map[string]interface{}); ok {
							finalReference = formatChunks(chunks)
						}
					}
					s.enrichChunksWithDocumentMetadata(ctx, finalReference, dialog.TenantID, openaiReq.IncludeRefMetadata, openaiReq.MetadataFields)
					addCitationChunkURLs(finalReference, citationBaseURL)
					if appendReferences {
						finalContent = appendOpenAIReferenceAppendix(finalContent, finalReference, effectiveReasoning == reasoningLevelAgentic)
					}
					if byName && (deferContent || fullContent == "") && finalContent != "" &&
						!sendEvent(OpenAIStreamEvent{Kind: OpenAIEventContent, Delta: finalContent}) {
						return
					}
					completed <- successfulReply(finalContent) || (finalContent == "" && successfulReply(fullContent))
					fullContent = finalContent
					completionTok = tokenizer.NumTokensFromString(finalContent)
					if reasoningText.Len() > 0 {
						completionTok += tokenizer.NumTokensFromString(reasoningText.String())
					}
					_ = sendEvent(OpenAIStreamEvent{
						Kind:             OpenAIEventFinal,
						FinalAnswer:      finalContent,
						FinalReference:   finalReference,
						PromptTokens:     promptTokens,
						CompletionTokens: completionTok,
						TotalTokens:      promptTokens + completionTok,
					})
					return
				}

				if byName {
					if result.streamExternalReasoning {
						if !sendEvent(OpenAIStreamEvent{Kind: OpenAIEventReasoning, Delta: result.Reasoning}) {
							return
						}
						reasoningText.WriteString(result.Reasoning)
					}
					if result.StartToThink {
						thinking = true
					}
					if result.EndToThink {
						thinking = false
					}
					if thinking {
						continue
					}
				}
				if !byName && result.Reasoning != "" {
					completionTok += tokenizer.NumTokensFromString(result.Reasoning)
					if !sendEvent(OpenAIStreamEvent{Kind: OpenAIEventReasoning, Delta: result.Reasoning}) {
						return
					}
				}

				if result.Answer != "" {
					delta := result.Answer
					fullContent += delta
					completionTok += tokenizer.NumTokensFromString(delta)
					if deferContent {
						continue
					}
					if !sendEvent(OpenAIStreamEvent{Kind: OpenAIEventContent, Delta: delta}) {
						return
					}
					if deltaCount < 3 {
						common.Debug("OpenAI first content delta",
							zap.Int("delta_index", deltaCount),
							zap.String("delta", result.Answer),
							zap.Int("delta_len", len(result.Answer)))
						deltaCount++
					}
				}
			}

			if ctx.Err() != nil {
				return
			}
			if byName {
				_ = sendEvent(OpenAIStreamEvent{Kind: OpenAIEventFailure})
				return
			}

			if finalReference == nil && openaiReq.NeedReference {
				finalReference = []FormattedChunk{}
				if ref, ok := lastResult.Reference["chunks"]; ok {
					if chunks, ok := ref.([]map[string]interface{}); ok {
						finalReference = formatChunks(chunks)
					}
				}
			}
			s.enrichChunksWithDocumentMetadata(ctx, finalReference, dialog.TenantID, openaiReq.IncludeRefMetadata, openaiReq.MetadataFields)
			_ = sendEvent(OpenAIStreamEvent{
				Kind:             OpenAIEventFinal,
				FinalAnswer:      strings.TrimSpace(fullContent),
				FinalReference:   finalReference,
				PromptTokens:     promptTokens,
				CompletionTokens: completionTok,
				TotalTokens:      promptTokens + completionTok,
			})
		}()
		if err := streamChatCompletionSSE(c, events, completionID, resolvedModel, openaiReq.NeedReference); err != nil {
			cancel()
			if !byName || !c.Writer.Written() {
				writeDataError(err.Error())
			}
		} else {
			select {
			case ok := <-completed:
				if ok {
					countStatelessReply(ctx, dialog.TenantID, dialog.ID)
				}
			default:
			}
		}
	} else {
		var finalResult AsyncChatResult
		found := false
		for result := range asyncResults {
			if result.Final {
				finalResult = result
				found = true
				break
			}
		}
		if !found {
			writeDataError("AsyncChat returned no final result")
			return
		}

		content := strings.TrimSpace(finalResult.Answer)
		if byName && strings.HasPrefix(content, "**ERROR**") {
			writeDataError(content)
			return
		}
		if finalResult.AnswerIsAuthoritative || appendReferences {
			content = strings.TrimSpace(ExtractVisibleAnswer(finalResult.Answer))
		}
		completionTokens := tokenizer.NumTokensFromString(content)
		resp := &OpenAICompletionResponse{
			Model:            openaiReq.Model,
			Content:          content,
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			TotalTokens:      promptTokens + completionTokens,
		}
		if openaiReq.NeedReference {
			resp.Reference = []FormattedChunk{}
			if ref, ok := finalResult.Reference["chunks"]; ok {
				if chunks, ok := ref.([]map[string]interface{}); ok {
					resp.Reference = formatChunks(chunks)
				}
			}
			s.enrichChunksWithDocumentMetadata(ctx, resp.Reference, dialog.TenantID, openaiReq.IncludeRefMetadata, openaiReq.MetadataFields)
			addCitationChunkURLs(resp.Reference, citationBaseURL)
		}
		if appendReferences {
			resp.Content = appendOpenAIReferenceAppendix(resp.Content, resp.Reference, effectiveReasoning == reasoningLevelAgentic)
			resp.CompletionTokens = tokenizer.NumTokensFromString(resp.Content)
			resp.TotalTokens = promptTokens + resp.CompletionTokens
		}
		if byName && finalResult.Reasoning != "" {
			resp.Reasoning = finalResult.Reasoning
			reasoningTokens := tokenizer.NumTokensFromString(resp.Reasoning)
			resp.CompletionTokens += reasoningTokens
			resp.TotalTokens += reasoningTokens
		}

		contextUsed := 0
		for _, m := range openaiReq.Messages {
			if c, ok := m["content"].(string); ok {
				contextUsed += tokenizer.NumTokensFromString(c)
			}
		}

		choices := []gin.H{{
			"index":         0,
			"finish_reason": "stop",
			"logprobs":      nil,
			"message":       openAICompletionMessage(resp, openaiReq.NeedReference),
		}}
		if resp.Reasoning != "" {
			contextUsed = tokenizer.NumTokensFromString(resp.Reasoning)
		}

		c.JSON(http.StatusOK, gin.H{
			"id":      completionID,
			"object":  "chat.completion",
			"created": getCreatedOrDefault(resp.Created),
			"model":   resp.Model,
			"usage": gin.H{
				"prompt_tokens":     resp.PromptTokens,
				"completion_tokens": resp.CompletionTokens,
				"total_tokens":      resp.PromptTokens + resp.CompletionTokens,
				"completion_tokens_details": gin.H{
					"reasoning_tokens":           contextUsed,
					"accepted_prediction_tokens": resp.CompletionTokens,
					"rejected_prediction_tokens": 0,
				},
			},
			"choices": choices,
		})
		if successfulReply(content) && len(c.Errors) == 0 {
			countStatelessReply(ctx, dialog.TenantID, dialog.ID)
		}
	}
	common.Info("OpenAIChatCompletions completed", zap.String("chat_id", chatID))
}

func openAICompletionMessage(resp *OpenAICompletionResponse, includeReference bool) gin.H {
	message := gin.H{"role": "assistant", "content": resp.Content}
	if resp.Reasoning != "" {
		message["reasoning_content"] = resp.Reasoning
	}
	if includeReference {
		message["reference"] = resp.Reference
	}
	return message
}

// MergeGenerationConfig merges request config into dialog.LLMSetting (mutating).
func (s *OpenAIChatService) MergeGenerationConfig(dialog *entity.Chat, config map[string]interface{}) {
	if config == nil {
		return
	}
	if dialog.LLMSetting == nil {
		dialog.LLMSetting = map[string]interface{}{}
	}
	for k, v := range config {
		dialog.LLMSetting[k] = v
	}
}

var openAIReferenceMarkdown = strings.NewReplacer(
	"\\", "\\\\", "&", "&amp;", "<", "&lt;", ">", "&gt;",
	"`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]",
	"~", "\\~", "!", "\\!",
)

// Match a source section by its heading and first numbered entry. Ordinary
// prose mentioning sources is kept, as are headings shown inside code fences.
var openAIReferenceAppendixPattern = regexp.MustCompile(
	`(?im)^[ \t]{0,3}(?:#{1,6}[ \t]+)?(?:\*\*|__)?` +
		`(?:引用原文|参考来源|参考文献|source excerpts|references|sources)[：:]?(?:\*\*|__)?[：:]?[ \t]*\r?\n` +
		`(?:[ \t]*\r?\n)*[ \t]{0,3}(?:[-*][ \t]+)?(?:\*\*|__)?\[(?:(?:ID|ref)[：:][ \t]*)?[0-9]+\]`,
)

func stripOpenAIReferenceAppendix(answer string) string {
	headings := openAIReferenceAppendixPattern.FindAllStringIndex(answer, -1)
	if len(headings) == 0 {
		return answer
	}
	protected := citationProtectedText.FindAllStringIndex(answer, -1)
	for _, heading := range headings {
		for len(protected) > 0 && protected[0][1] <= heading[0] {
			protected = protected[1:]
		}
		if len(protected) == 0 || heading[0] < protected[0][0] {
			return strings.TrimRightFunc(answer[:heading[0]], unicode.IsSpace)
		}
	}
	return answer
}

func parseCitationBaseURL(value string) *url.URL {
	baseURL, err := url.Parse(strings.TrimSpace(value))
	if err != nil || baseURL.Hostname() == "" || baseURL.User != nil ||
		(baseURL.Scheme != "https" && baseURL.Scheme != "http") {
		return nil
	}
	return baseURL
}

func addCitationChunkURLs(references []FormattedChunk, baseURL *url.URL) {
	if baseURL == nil {
		return
	}
	for i := range references {
		source := &references[i]
		if source.DatasetID == "" || source.DocumentID == "" || source.ID == "" {
			continue
		}
		target := baseURL.JoinPath("chunk", "parsed", "chunks")
		target.RawQuery = url.Values{
			"id":       {source.DatasetID},
			"doc_id":   {source.DocumentID},
			"chunk_id": {source.ID},
		}.Encode()
		target.ForceQuery = false
		target.Fragment = ""
		target.RawFragment = ""
		source.ChunkURL = target.String()
	}
}

func appendOpenAIReferenceAppendix(answer string, references []FormattedChunk, agentic bool) string {
	answer = stripOpenAIReferenceAppendix(answer)
	if answer == "" || len(references) == 0 {
		return answer
	}
	var appendix strings.Builder
	seen := make(map[int]bool)
	answer = rewriteCitationProse(answer, CitationMarkerPattern, func(marker string) string {
		digits := normalizeArabicDigits(strings.TrimSpace(strings.TrimPrefix(marker[1:len(marker)-1], "ID:")))
		index, err := strconv.Atoi(digits)
		if err != nil || (len(digits) > 1 && digits[0] == '0') {
			return marker
		}
		if agentic && !strings.HasPrefix(marker, "[ID:") {
			index--
		}
		if index < 0 || index >= len(references) {
			return marker
		}
		label := fmt.Sprintf("[%d]", index+1)
		if seen[index] {
			return label
		}
		seen[index] = true
		source := references[index]
		if strings.TrimSpace(source.Content) == "" {
			return label
		}
		name := strings.Join(strings.Fields(source.DocumentName), " ")
		if name == "" {
			name = "来源片段"
		}
		fmt.Fprintf(&appendix, "\n\n**%s %s**", label, openAIReferenceMarkdown.Replace(name))
		if source.ChunkURL != "" {
			fmt.Fprintf(&appendix, " · [查看原文切片](<%s>)", source.ChunkURL)
		}
		appendix.WriteByte('\n')
		for line := range strings.SplitSeq(source.Content, "\n") {
			// Leading spaces and tabs can turn a quoted paragraph into code.
			appendix.WriteString("\n> ")
			appendix.WriteString(openAIReferenceMarkdown.Replace(strings.TrimLeft(line, " \t")))
		}
		return label
	})
	if appendix.Len() == 0 {
		return answer
	}
	return answer + "\n\n**引用原文**" + appendix.String()
}

// filterMessages drops system messages and leading assistant messages.
func (s *OpenAIChatService) filterMessages(messages []map[string]interface{}) []map[string]interface{} {
	var out []map[string]interface{}
	for _, m := range messages {
		role, _ := m["role"].(string)
		if role == "system" {
			continue
		}
		if role == "assistant" && len(out) == 0 {
			continue
		}
		out = append(out, m)
	}
	return out
}

// cleanCitationMarkers strips "##N$$" markers from the answer.
func cleanCitationMarkers(s string) string {
	citationMarkerRegex := regexp.MustCompile(`##\d+\$\$`)
	return citationMarkerRegex.ReplaceAllString(s, "")
}

// isContentDelta filters out "[DONE]" leaked by some drivers.
func isContentDelta(answer *string) bool {
	if answer == nil {
		return false
	}
	if *answer == "" {
		return false
	}
	if *answer == "[DONE]" {
		return false
	}
	return true
}

// openAIChatKwargs leaves retrieval mode to the assistant's prompt_config.
func openAIChatKwargs(needReference bool, docIDsStr string) map[string]interface{} {
	kwargs := map[string]interface{}{
		"toolcall_session": nil, // no tool calls on OpenAI-compat path
		"tools":            nil,
		"quote":            needReference,
	}
	if docIDsStr != "" {
		kwargs["doc_ids"] = docIDsStr
	}
	return kwargs
}

// extractGenerationConfig mirrors Python's extract_generation_config.
func extractGenerationConfig(req *OpenAIChatRequest) map[string]interface{} {
	cfg := make(map[string]interface{})
	if req.Temperature != nil {
		cfg["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		cfg["top_p"] = *req.TopP
	}
	if req.MaxTokens != nil {
		cfg["max_tokens"] = float64(*req.MaxTokens)
	}
	if req.FrequencyPenalty != nil {
		cfg["frequency_penalty"] = *req.FrequencyPenalty
	}
	if req.PresencePenalty != nil {
		cfg["presence_penalty"] = *req.PresencePenalty
	}
	return cfg
}

// NormalizeOpenAIMessageContent coerces OpenAI message content to text and
// drops unsupported non-text parts.
func NormalizeOpenAIMessageContent(content interface{}) (string, error) {
	if content == nil {
		return "", nil
	}
	if s, ok := content.(string); ok {
		return s, nil
	}
	if arr, ok := content.([]interface{}); ok {
		parts := make([]string, 0, len(arr))
		for _, p := range arr {
			pm, ok := p.(map[string]interface{})
			if !ok {
				continue
			}
			if pm["type"] != "text" {
				continue
			}
			t, _ := pm["text"].(string)
			parts = append(parts, t)
		}
		return joinNonEmpty(parts, "\n"), nil
	}
	return "", fmt.Errorf("messages[].content must be a string or an array of content parts.")
}

// normalizeOpenAIMessages normalizes message content for all messages.
func normalizeOpenAIMessages(messages []map[string]interface{}) ([]map[string]interface{}, error) {
	out := make([]map[string]interface{}, 0, len(messages))
	for _, m := range messages {
		normalized := make(map[string]interface{}, len(m))
		for k, v := range m {
			normalized[k] = v
		}
		c, err := NormalizeOpenAIMessageContent(m["content"])
		if err != nil {
			return nil, err
		}
		normalized["content"] = c
		out = append(out, normalized)
	}
	return out, nil
}

// joinNonEmpty joins strings with sep, skipping empties.
func joinNonEmpty(parts []string, sep string) string {
	nonEmpty := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	out := ""
	for i, p := range nonEmpty {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// getValue reads chunk[m1] falling back to chunk[m2].
func getValue(chunk map[string]interface{}, k1, k2 string) interface{} {
	if v, ok := chunk[k1]; ok {
		return v
	}
	return chunk[k2]
}

func strVal(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// formatChunks normalizes chunk fields to a canonical schema, matching Python's chunks_format.
func formatChunks(chunks []map[string]interface{}) []FormattedChunk {
	out := make([]FormattedChunk, 0, len(chunks))
	for _, chunk := range chunks {
		out = append(out, FormattedChunk{
			ID:               strVal(getValue(chunk, "chunk_id", "id")),
			Content:          strVal(getValue(chunk, "content", "content_with_weight")),
			DocumentID:       strVal(getValue(chunk, "doc_id", "document_id")),
			DocumentName:     strVal(getValue(chunk, "docnm_kwd", "document_name")),
			DatasetID:        strVal(getValue(chunk, "kb_id", "dataset_id")),
			ImageID:          strVal(getValue(chunk, "image_id", "img_id")),
			Positions:        getValue(chunk, "positions", "position_int"),
			URL:              chunk["url"],
			Similarity:       sanitizeJSONFloats(chunk["similarity"]),
			VectorSimilarity: sanitizeJSONFloats(chunk["vector_similarity"]),
			TermSimilarity:   sanitizeJSONFloats(chunk["term_similarity"]),
			RowID:            chunk["row_id"],
			DocType:          getValue(chunk, "doc_type_kwd", "doc_type"),
			DocumentMetadata: chunk["document_metadata"],
			WikiPages:        chunk["wiki_pages"],
			GraphRelations:   chunk["graph_relations"],
		})
	}
	return out
}

// enrichChunksWithDocumentMetadata enriches chunks with document metadata.
// Mirrors Python's enrich_chunks_with_document_metadata() in
// api/utils/reference_metadata_utils.py.
// When fields is a non-nil empty slice (explicitly provided as []), enrichment
// is skipped — matching Python's behavior for {"fields": []}.
func (s *OpenAIChatService) enrichChunksWithDocumentMetadata(ctx context.Context, chunks []FormattedChunk, tenantID string, include bool, fields []string) {
	if !include || len(chunks) == 0 || s == nil || s.pipeline.MetadataSvc == nil {
		return
	}
	if fields != nil && len(fields) == 0 {
		return
	}
	maps := make([]map[string]interface{}, len(chunks))
	for i, ch := range chunks {
		maps[i] = map[string]interface{}{
			"kb_id":             ch.DatasetID,
			"doc_id":            ch.DocumentID,
			"document_metadata": ch.DocumentMetadata,
		}
	}
	s.pipeline.MetadataSvc.EnrichChunksWithDocMetadata(ctx, maps, tenantID, fields)
	for i, m := range maps {
		if md, ok := m["document_metadata"]; ok {
			chunks[i].DocumentMetadata = md
		}
	}
}

// streamChatCompletionSSE drains events and writes SSE chunks.
func streamChatCompletionSSE(
	c *gin.Context,
	events <-chan OpenAIStreamEvent,
	completionID string,
	requestedModel string,
	needReference bool,
) error {
	c.Header("Cache-control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Content-Type", "text/event-stream; charset=utf-8")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return fmt.Errorf("streaming unsupported")
	}

	writeSSE := func(payload gin.H) error {
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := c.Writer.Write([]byte("data:")); err != nil {
			return err
		}
		if _, err := c.Writer.Write(body); err != nil {
			return err
		}
		if _, err := c.Writer.Write([]byte("\n\n")); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	for ev := range events {
		switch ev.Kind {
		case OpenAIEventContent:
			chunk := gin.H{
				"id":                 completionID,
				"object":             "chat.completion.chunk",
				"created":            time.Now().Unix(),
				"model":              requestedModel,
				"system_fingerprint": "",
				"usage":              nil,
				"choices": []gin.H{{
					"index": 0,
					"delta": gin.H{
						"role":              "assistant",
						"content":           ev.Delta,
						"reasoning_content": nil,
						"function_call":     nil,
						"tool_calls":        nil,
					},
					"finish_reason": nil,
					"logprobs":      nil,
				}},
			}
			if err := writeSSE(chunk); err != nil {
				return err
			}

		case OpenAIEventReasoning:
			chunk := gin.H{
				"id":                 completionID,
				"object":             "chat.completion.chunk",
				"created":            time.Now().Unix(),
				"model":              requestedModel,
				"system_fingerprint": "",
				"usage":              nil,
				"choices": []gin.H{{
					"index": 0,
					"delta": gin.H{
						"role":              "assistant",
						"content":           nil,
						"reasoning_content": ev.Delta,
						"function_call":     nil,
						"tool_calls":        nil,
					},
					"finish_reason": nil,
					"logprobs":      nil,
				}},
			}
			if err := writeSSE(chunk); err != nil {
				return err
			}

		case OpenAIEventError:
			chunk := gin.H{
				"id":                 completionID,
				"object":             "chat.completion.chunk",
				"created":            time.Now().Unix(),
				"model":              requestedModel,
				"system_fingerprint": "",
				"usage":              nil,
				"choices": []gin.H{{
					"index": 0,
					"delta": gin.H{
						"role":              "assistant",
						"content":           "**ERROR**: " + ev.Error,
						"reasoning_content": nil,
						"function_call":     nil,
						"tool_calls":        nil,
					},
					"finish_reason": nil,
					"logprobs":      nil,
				}},
			}
			if err := writeSSE(chunk); err != nil {
				return err
			}

		case OpenAIEventFailure:
			const message = "The chat assistant could not complete the request."
			if !c.Writer.Written() {
				c.Header("Content-Type", "application/json; charset=utf-8")
				WriteOpenAIError(c, http.StatusBadGateway, message, "completion_failed")
				return nil
			}
			if err := writeSSE(openAIErrorPayload(http.StatusBadGateway, message, "completion_failed")); err != nil {
				return err
			}

		case OpenAIEventFinal:
			delta := gin.H{
				"role":              "assistant",
				"content":           nil,
				"reasoning_content": nil,
				"function_call":     nil,
				"tool_calls":        nil,
			}
			if needReference {
				delta["reference"] = ev.FinalReference
				delta["final_content"] = ev.FinalAnswer
			}
			chunk := gin.H{
				"id":                 completionID,
				"object":             "chat.completion.chunk",
				"created":            time.Now().Unix(),
				"model":              requestedModel,
				"system_fingerprint": "",
				"usage": gin.H{
					"prompt_tokens":     ev.PromptTokens,
					"completion_tokens": ev.CompletionTokens,
					"total_tokens":      ev.TotalTokens,
				},
				"choices": []gin.H{{
					"index":         0,
					"delta":         delta,
					"finish_reason": "stop",
					"logprobs":      nil,
				}},
			}
			if err := writeSSE(chunk); err != nil {
				return err
			}
		}
	}

	// Always terminate with data: [DONE]\n\n.
	if _, err := c.Writer.Write([]byte("data: [DONE]\n\n")); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

// writeArgError writes a 101 JSON error envelope (malformed request).
func (s *OpenAIChatService) writeArgError(c *gin.Context, msg string) {
	common.RespondError(c, common.CodeArgumentError, msg)
}

// writeDataError writes a 102 JSON error envelope (service failure).
func (s *OpenAIChatService) writeDataError(c *gin.Context, msg string) {
	common.RespondError(c, common.CodeDataError, msg)
}

// WriteOpenAIError writes an HTTP error in the OpenAI API format.
func WriteOpenAIError(c *gin.Context, status int, message, code string) {
	c.AbortWithStatusJSON(status, openAIErrorPayload(status, message, code))
}

func openAIErrorPayload(status int, message, code string) gin.H {
	errorType := "invalid_request_error"
	if status == http.StatusUnauthorized {
		errorType = "authentication_error"
	} else if status == http.StatusForbidden {
		errorType = "permission_error"
	} else if status >= http.StatusInternalServerError {
		errorType = "server_error"
	}
	return gin.H{"error": gin.H{"message": message, "type": errorType, "param": nil, "code": code}}
}

func getCreatedOrDefault(created *int64) int64 {
	if created != nil {
		return *created
	}
	return time.Now().Unix()
}
