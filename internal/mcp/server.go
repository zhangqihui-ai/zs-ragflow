// Package mcp exposes native RAGFlow services through the official MCP SDK.
package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Connector is the service boundary shared by both MCP transports.
type Connector interface {
	ListDatasets(context.Context, int, int, string, bool) (string, error)
	ListChats(context.Context, int, int, string, bool) (string, error)
	Retrieval(context.Context, RetrievalRequest) (string, error)
	Ask(context.Context, AskRequest) (json.RawMessage, error)
}

type AskRequest struct {
	ChatID    string `json:"chat_id"`
	Question  string `json:"question"`
	SessionID string `json:"session_id,omitempty"`
}

type PublishedAskRequest struct {
	Question  string `json:"question" jsonschema:"Question to ask the published assistant"`
	SessionID string `json:"session_id,omitempty" jsonschema:"Session ID from a previous call to this endpoint"`
}

type RetrievalRequest struct {
	DatasetIDs             []string `json:"dataset_ids"`
	DocumentIDs            []string `json:"document_ids"`
	Question               string   `json:"question"`
	Page                   int      `json:"page"`
	PageSize               int      `json:"page_size"`
	SimilarityThreshold    float64  `json:"similarity_threshold"`
	VectorSimilarityWeight float64  `json:"vector_similarity_weight"`
	TopK                   int      `json:"top_k"`
	RerankID               string   `json:"rerank_id,omitempty"`
	Keyword                bool     `json:"keyword"`
}

// toolsJSON contains the public MCP input schemas and descriptions.
//
//go:embed tools.json
var toolsJSON []byte

func loadTools() []*sdk.Tool {
	var tools []*sdk.Tool
	if err := json.Unmarshal(toolsJSON, &tools); err != nil {
		panic(err)
	}
	return tools
}

func toolsForEndpoint(tools []*sdk.Tool, questionAnsweringOnly bool) []*sdk.Tool {
	if questionAnsweringOnly {
		return tools[2:]
	}
	return tools
}

// PublishedTools returns the tool definitions without request-specific resource lists.
func PublishedTools(questionAnsweringOnly bool) []*sdk.Tool {
	return toolsForEndpoint(loadTools(), questionAnsweringOnly)
}

func textResult(text string) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}

func newServer(ctx context.Context, connector Connector, opts Options) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "ragflow-mcp-server", Version: "1.0.0"}, &sdk.ServerOptions{
		Capabilities:              &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
		SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"},
	})
	var tools []*sdk.Tool
	if assistant := opts.PublishedAssistant; assistant != nil {
		name := strings.TrimSpace(assistant.Name)
		title := "Ask published assistant"
		description := "Ask this published chat assistant and return the answer with citations when available."
		if name != "" {
			title = "Ask " + name
			description = fmt.Sprintf("Ask the published chat assistant %q and return the answer with citations when available.", name)
		}
		if scope := strings.TrimSpace(assistant.Description); scope != "" {
			description += "\n\nAssistant description: " + scope
		}
		description += "\n\nSend question to ask. Reuse the returned session_id to continue the conversation."
		sdk.AddTool(server, &sdk.Tool{
			Name:        "zs-rag_ask",
			Title:       title,
			Description: description,
		}, func(ctx context.Context, _ *sdk.CallToolRequest, input PublishedAskRequest) (*sdk.CallToolResult, any, error) {
			result, err := assistant.Ask(ctx, input)
			return askToolResult(result, err)
		})
	} else {
		tools = registerTools(server, connector, opts.QuestionAnsweringOnly)
	}
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(callCtx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			callCtx, cancel := context.WithTimeout(callCtx, 60*time.Second)
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			if opts.PublishedAssistant == nil {
				return handleCatalogRequest(callCtx, method, req, next, connector, tools, opts.QuestionAnsweringOnly)
			}
			return next(callCtx, method, req)
		}
	})
	return server
}

func askToolResult(result json.RawMessage, err error) (*sdk.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	out := textResult(string(result))
	out.StructuredContent = result
	return out, nil, nil
}

func registerTools(server *sdk.Server, connector Connector, questionAnsweringOnly bool) []*sdk.Tool {
	tools := loadTools()
	type pageInput struct {
		Page     int `json:"page"`
		PageSize int `json:"page_size"`
	}
	if !questionAnsweringOnly {
		sdk.AddTool(server, tools[0], func(ctx context.Context, _ *sdk.CallToolRequest, input RetrievalRequest) (*sdk.CallToolResult, any, error) {
			text, err := connector.Retrieval(ctx, input)
			return textResult(text), nil, err
		})
		sdk.AddTool(server, tools[1], func(ctx context.Context, _ *sdk.CallToolRequest, input pageInput) (*sdk.CallToolResult, any, error) {
			text, err := connector.ListDatasets(ctx, input.Page, input.PageSize, "create_time", true)
			return textResult(text), nil, err
		})
	}
	sdk.AddTool(server, tools[2], func(ctx context.Context, _ *sdk.CallToolRequest, input pageInput) (*sdk.CallToolResult, any, error) {
		text, err := connector.ListChats(ctx, input.Page, input.PageSize, "create_time", true)
		return textResult(text), nil, err
	})
	sdk.AddTool(server, tools[3], func(ctx context.Context, _ *sdk.CallToolRequest, input AskRequest) (*sdk.CallToolResult, any, error) {
		result, err := connector.Ask(ctx, input)
		return askToolResult(result, err)
	})
	return toolsForEndpoint(tools, questionAnsweringOnly)
}

func handleCatalogRequest(ctx context.Context, method string, req sdk.Request, next sdk.MethodHandler, connector Connector, tools []*sdk.Tool, questionAnsweringOnly bool) (sdk.Result, error) {
	if method == "tools/list" {
		var datasets string
		if !questionAnsweringOnly {
			var err error
			datasets, err = connector.ListDatasets(ctx, 1, -1, "create_time", true)
			if err != nil {
				return nil, err
			}
		}
		chats, err := connector.ListChats(ctx, 1, 30, "create_time", true)
		if err != nil {
			return nil, err
		}
		// Descriptions are built for this request, never stored on a shared server.
		// They include this caller's datasets and chats, so the result is not shareable.
		result := &sdk.ListToolsResult{Tools: make([]*sdk.Tool, len(tools))}
		result.CacheScope = "private"
		for i, tool := range tools {
			copy := *tool
			switch tool.Name {
			case "zs-rag_list_chats":
				copy.Description += chats
			case "zs-rag_retrieval":
				copy.Description += " Below is the list of all available datasets, including their descriptions and IDs:" + datasets
			case "zs-rag_list_datasets":
				copy.Description += datasets
			}
			result.Tools[i] = &copy
		}
		return result, nil
	}
	if method == "tools/call" {
		call := req.(*sdk.CallToolRequest)
		if !slices.ContainsFunc(tools, func(tool *sdk.Tool) bool { return tool.Name == call.Params.Name }) {
			result := textResult(fmt.Sprintf("Tool not found: %s", call.Params.Name))
			result.IsError = true
			return result, nil
		}
	}
	return next(ctx, method, req)
}
