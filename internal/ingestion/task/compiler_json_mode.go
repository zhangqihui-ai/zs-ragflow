package task

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	appcommon "ragflow/internal/common"
	"ragflow/internal/entity/models"
	kc "ragflow/internal/ingestion/component/knowledge_compiler/common"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

const (
	compilerSchemaMode    = "json_schema"
	compilerObjectMode    = "json_object"
	compilerPromptMode    = "prompt"
	compilerProbeToken    = "schema_ok_7f3"
	compilerProbeTimeout  = 45 * time.Second
	compilerCapabilityTTL = 30 * time.Minute
)

type compilerJSONCapability struct {
	supported bool
	reason    string
	expiresAt time.Time
}

type compilerJSONCache struct {
	mu      sync.Mutex
	entries map[string]compilerJSONCapability
	probes  singleflight.Group
}

var compilerJSONModes compilerJSONCache

func (c *compilerJSONCache) lookup(key string) (compilerJSONCapability, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	return entry, ok && time.Now().Before(entry.expiresAt)
}

func (c *compilerJSONCache) remember(key string, entry compilerJSONCapability) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]compilerJSONCapability)
	}
	now := time.Now()
	for key, stored := range c.entries {
		if !now.Before(stored.expiresAt) {
			delete(c.entries, key)
		}
	}
	entry.expiresAt = now.Add(compilerCapabilityTTL)
	c.entries[key] = entry
}

func compilerModelProbeKey(tenantID string, model *models.ChatModel, config models.ChatConfig) string {
	identity := []string{tenantID, model.ModelDriver.Name()}
	if model.ModelName != nil {
		identity = append(identity, *model.ModelName)
	}
	if info := model.Info(); info != nil {
		identity = append(identity, info.InstanceID, info.ID)
		if config.Thinking == nil && info.Thinking != nil {
			config.Thinking = &info.Thinking.DefaultValue
		}
	}
	if model.APIConfig != nil {
		for _, setting := range []*string{model.APIConfig.BaseURL, model.APIConfig.Region, model.APIConfig.ApiKey} {
			value := ""
			if setting != nil {
				value = *setting
			}
			identity = append(identity, value)
		}
	}
	if config.Thinking != nil {
		identity = append(identity, fmt.Sprint(*config.Thinking))
	}
	encoded, _ := json.Marshal(identity)
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func compilerSchemaFormat(name string, schema map[string]any) map[string]any {
	return map[string]any{"type": compilerSchemaMode, "json_schema": map[string]any{
		"name": name, "strict": true, "schema": schema,
	}}
}

func (c *compilerJSONCache) capability(ctx context.Context, key, mode string, model *models.ChatModel, config models.ChatConfig) (compilerJSONCapability, error) {
	key += "/" + mode
	if entry, ok := c.lookup(key); ok {
		return entry, nil
	}
	result := c.probes.DoChan(key, func() (any, error) {
		if entry, ok := c.lookup(key); ok {
			return entry, nil
		}
		probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), compilerProbeTimeout)
		defer cancel()
		entry, err := probeCompilerJSON(probeCtx, mode, model, config)
		if err == nil {
			c.remember(key, entry)
			appcommon.InfoCtx(probeCtx, "Compiler JSON capability",
				zap.String("mode", mode), zap.Bool("supported", entry.supported), zap.String("reason", entry.reason))
		}
		return entry, err
	})
	select {
	case <-ctx.Done():
		return compilerJSONCapability{}, ctx.Err()
	case probe := <-result:
		if probe.Err != nil {
			return compilerJSONCapability{}, probe.Err
		}
		return probe.Val.(compilerJSONCapability), nil
	}
}

func probeCompilerJSON(ctx context.Context, mode string, model *models.ChatModel, config models.ChatConfig) (compilerJSONCapability, error) {
	prompt := `Return a single JSON object with a short test message.`
	config.ResponseFormat = map[string]any{"type": compilerObjectMode}
	if mode == compilerSchemaMode {
		prompt = `Return a JSON object with a test message in a field named "result".`
		config.ResponseFormat = compilerSchemaFormat("schema_probe", kc.ObjectSchema(map[string]any{
			"probe": map[string]any{"type": "string", "enum": []string{compilerProbeToken}},
		}))
	}
	// Keep the production thinking mode, but use the model's default output
	// budget for probes so a node-specific cap cannot masquerade as incompatibility.
	resp, err := model.ChatWithMessages(ctx, []models.Message{{Role: "user", Content: prompt}}, &models.ChatConfig{
		Thinking: config.Thinking, ResponseFormat: config.ResponseFormat,
	}, nil)
	if err != nil {
		if compilerFormatRejected(err, mode) {
			return compilerJSONCapability{reason: "provider rejected response format"}, nil
		}
		return compilerJSONCapability{}, fmt.Errorf("probe compiler %s: %w", mode, err)
	}
	if resp == nil || resp.Answer == nil {
		return compilerJSONCapability{}, fmt.Errorf("probe compiler %s returned no answer", mode)
	}
	if resp.Refused {
		return compilerJSONCapability{}, fmt.Errorf("probe compiler %s was refused", mode)
	}
	if resp.FinishReason != "" && resp.FinishReason != "stop" {
		return compilerJSONCapability{}, fmt.Errorf("probe compiler %s did not complete normally (finish_reason=%s)", mode, resp.FinishReason)
	}
	var output any
	if json.Unmarshal([]byte(*resp.Answer), &output) != nil {
		// A completed answer wrapped in prose/fences demonstrates that the
		// provider did not enforce JSON on the wire. Empty or incomplete
		// answers remain inconclusive and do not change the cached mode.
		if cleaned, err := kc.RepairJSONText(*resp.Answer); err == nil && strings.Contains(*resp.Answer, "```") && json.Valid([]byte(cleaned)) {
			return compilerJSONCapability{reason: "provider returned fenced JSON instead of enforcing the format"}, nil
		}
		return compilerJSONCapability{}, fmt.Errorf("probe compiler %s returned invalid JSON", mode)
	}
	object, isObject := output.(map[string]any)
	if mode == compilerSchemaMode {
		if len(object) == 1 && object["probe"] == compilerProbeToken {
			return compilerJSONCapability{supported: true, reason: "probe matched schema"}, nil
		}
		if _, followedPrompt := object["result"].(string); followedPrompt {
			return compilerJSONCapability{reason: "provider ignored schema in probe"}, nil
		}
	} else {
		if isObject {
			return compilerJSONCapability{supported: true, reason: "probe returned an object"}, nil
		}
		if _, ok := output.([]any); ok {
			return compilerJSONCapability{reason: "provider ignored object mode in probe"}, nil
		}
	}
	return compilerJSONCapability{}, fmt.Errorf("probe compiler %s returned an inconclusive response", mode)
}

func compilerFormatRejected(err error, mode string) bool {
	var status *models.APIStatusError
	if !errors.As(err, &status) || (status.Status != 400 && status.Status != 422) {
		return false
	}
	body := strings.ToLower(status.Body)
	mentionsFormat := strings.Contains(body, "response_format") || strings.Contains(body, mode)
	if mode == compilerSchemaMode {
		mentionsFormat = mentionsFormat || strings.Contains(body, "structured output") || strings.Contains(body, "json schema")
	}
	rejected := strings.Contains(body, "not support") || strings.Contains(body, "unsupported") ||
		strings.Contains(body, "unknown field") || strings.Contains(body, "unrecognized") ||
		strings.Contains(body, "extra inputs are not permitted") || strings.Contains(body, "input should be") ||
		(mode == compilerSchemaMode && (strings.Contains(body, "invalid schema") || strings.Contains(body, "invalid json schema")))
	return mentionsFormat && rejected
}

func (c *compilerJSONCache) chat(ctx context.Context, tenantID string, model *models.ChatModel, messages []models.Message, config models.ChatConfig, output *kc.JSONOutput) (*models.ChatResponse, error) {
	key := compilerModelProbeKey(tenantID, model, config)
	if output != nil {
		schema, err := json.Marshal(output.Schema)
		if err != nil {
			return nil, err
		}
		schemaKey := fmt.Sprintf("%s/schema/%x", key, sha256.Sum256(schema))
		if _, rejected := c.lookup(schemaKey); !rejected {
			entry, err := c.capability(ctx, key, compilerSchemaMode, model, config)
			if err != nil {
				return nil, err
			}
			if entry.supported {
				config.ResponseFormat = compilerSchemaFormat(output.Name, output.Schema)
				resp, err := callCompilerJSON(ctx, model, messages, config, output.Name, compilerSchemaMode)
				if !compilerFormatRejected(err, compilerSchemaMode) {
					return resp, err
				}
				c.remember(schemaKey, compilerJSONCapability{reason: "provider rejected stage schema"})
				appcommon.InfoCtx(ctx, "Compiler JSON fallback",
					zap.String("stage", output.Name), zap.String("reason", "provider rejected stage schema"))
			}
		}
	}
	entry, err := c.capability(ctx, key, compilerObjectMode, model, config)
	if err != nil {
		return nil, err
	}
	stage := "json_extraction"
	if output != nil {
		stage = output.Name
	}
	if entry.supported {
		config.ResponseFormat = map[string]any{"type": compilerObjectMode}
		resp, err := callCompilerJSON(ctx, model, messages, config, stage, compilerObjectMode)
		if !compilerFormatRejected(err, compilerObjectMode) {
			return resp, err
		}
		c.remember(key+"/"+compilerObjectMode, compilerJSONCapability{reason: "provider rejected object mode"})
		appcommon.InfoCtx(ctx, "Compiler JSON fallback",
			zap.String("stage", stage), zap.String("reason", "provider rejected object mode"))
	}
	config.ResponseFormat = nil
	return callCompilerJSON(ctx, model, messages, config, stage, compilerPromptMode)
}

func callCompilerJSON(ctx context.Context, model *models.ChatModel, messages []models.Message, config models.ChatConfig, stage, mode string) (*models.ChatResponse, error) {
	resp, err := model.ChatWithMessages(ctx, messages, &config, nil)
	if err == nil && resp != nil {
		appcommon.DebugCtx(ctx, "Compiler JSON response",
			zap.String("stage", stage), zap.String("mode", mode), zap.String("finish_reason", resp.FinishReason))
	}
	return resp, err
}
