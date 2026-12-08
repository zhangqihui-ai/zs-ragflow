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
	Question  string `json:"question" jsonschema:"向当前已绑定的聊天助手提出的本轮问题。"`
	SessionID string `json:"session_id,omitempty" jsonschema:"首次向当前助手提问或用户开启新会话时省略。同一会话继续向该助手提问时，必须传入最近一次成功返回的 session_id。即使更换话题或改写问题，也要复用该值。"`
}

const publishedAskOutputSchema = `{
  "type": "object",
  "required": ["chat_id", "session_id", "message_id", "answer", "citations"],
  "properties": {
    "chat_id": {"type": "string", "description": "当前入口绑定的聊天助手标识。"},
    "session_id": {"type": "string", "description": "会话标识。请保存此值，并在同一会话下次调用该助手时传回。"},
    "message_id": {"type": "string", "description": "本轮回答的消息标识。"},
    "answer": {"type": "string", "description": "Markdown 格式的答案正文。保留 [1] 等引用编号，编号对应 citations 中的 number。"},
    "citations": {
      "type": "array",
      "description": "正文引用的来源列表。空数组表示本轮未返回引文。",
      "items": {
        "type": "object",
        "required": ["number", "document_name", "chunk_id", "excerpt"],
        "properties": {
          "number": {"type": "integer", "minimum": 1, "description": "对应 answer 正文中的 [N] 引用编号。"},
          "document_name": {"type": "string", "description": "展示给用户的来源文档名称。"},
          "excerpt": {"type": "string", "description": "引用切片中的原文摘录。"},
          "url": {"type": "string", "description": "可用时提供原文链接。展示时保留完整地址和全部查询参数。"},
          "chunk_id": {"type": "string", "description": "引用切片标识。"},
          "document_id": {"type": "string", "description": "来源文档标识。"},
          "dataset_id": {"type": "string", "description": "来源知识库标识。"}
        }
      }
    }
  }
}`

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

// PublishedAssistantTool describes the ask tool for a single published assistant.
func PublishedAssistantTool(name, assistantDescription string) *sdk.Tool {
	name = strings.TrimSpace(name)
	title := "聊天助手问答"
	description := "向当前已绑定的聊天助手提问，返回答案和可用的引文。"
	if name != "" {
		title = name + "问答"
		description = fmt.Sprintf("向「%s」聊天助手提问，返回答案和可用的引文。", name)
	}
	if scope := strings.TrimSpace(assistantDescription); scope != "" {
		description += "\n\n助手描述：" + scope
	}
	description += "\n\n传入 question 提问。首次提问或用户开启新会话时省略 session_id。" +
		"同一会话继续向当前助手提问时，每轮都要传入最近一次成功返回的 session_id。" +
		"即使更换话题或改写问题，也要复用该值。取不到 session_id 时，请勿猜测。"
	description += "\n\n展示 answer 时保留正文中的引用编号。将 [N] 与 citations[].number 对应，并列出来源的 document_name 和 excerpt。" +
		"有 url 时，将文档名显示为可点击的链接，保留完整地址和全部查询参数。citations 为空时省略来源区。"
	return &sdk.Tool{
		Name:         "zs-rag_ask",
		Title:        title,
		Description:  description,
		OutputSchema: json.RawMessage(publishedAskOutputSchema),
	}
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
		sdk.AddTool(server, PublishedAssistantTool(assistant.Name, assistant.Description), func(ctx context.Context, _ *sdk.CallToolRequest, input PublishedAskRequest) (*sdk.CallToolResult, json.RawMessage, error) {
			result, err := assistant.Ask(ctx, input)
			return nil, result, err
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
