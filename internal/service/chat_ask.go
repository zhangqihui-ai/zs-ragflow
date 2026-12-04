package service

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"ragflow/internal/dao"
	"ragflow/internal/engine/kvrocks"
	"ragflow/internal/entity"
)

// AskResult is the completed turn returned to the MCP caller.
type AskResult struct {
	ChatID    string        `json:"chat_id"`
	SessionID string        `json:"session_id"`
	MessageID string        `json:"message_id"`
	Answer    string        `json:"answer"`
	Citations []AskCitation `json:"citations"`
}

// AskCitation is a source cited in the visible answer.
type AskCitation struct {
	Number       int    `json:"number"`
	DatasetID    string `json:"dataset_id,omitempty"`
	DocumentID   string `json:"document_id,omitempty"`
	DocumentName string `json:"document_name"`
	ChunkID      string `json:"chunk_id"`
	Excerpt      string `json:"excerpt"`
	URL          string `json:"url,omitempty"`
}

// Ask runs one Agentic RAG turn and saves it to the caller's chat session.
func (s *ChatSessionService) Ask(ctx context.Context, chatID, sessionID, question string) (AskResult, error) {
	return s.ask(ctx, chatID, sessionID, question, map[string]interface{}{"reasoning": reasoningLevelAgentic})
}

// AskPublished runs the saved retrieval mode in the published MCP conversation scope.
func (s *ChatSessionService) AskPublished(ctx context.Context, chatID, sessionID, question, scope string) (AskResult, error) {
	if scope == "" {
		return AskResult{}, ErrChatMCPUnpublished
	}
	return s.ask(dao.WithMCPSessionScope(ctx, scope), chatID, sessionID, question, nil)
}

func (s *ChatSessionService) ask(ctx context.Context, chatID, sessionID, question string, kwargs map[string]interface{}) (AskResult, error) {
	chatID, sessionID, question = strings.TrimSpace(chatID), strings.TrimSpace(sessionID), strings.TrimSpace(question)
	if chatID == "" || question == "" {
		return AskResult{}, errors.New("chat_id and question are required")
	}
	turn, err := s.chatCompletions(ctx, chatID, sessionID, nil, question, nil, "", nil,
		kwargs, false, false, nil, true)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return AskResult{}, errors.New("Agentic RAG timed out")
		}
		return AskResult{}, err
	}
	ref, _ := turn["reference"].(map[string]interface{})
	chunks, _ := ref["chunks"].([]map[string]interface{})
	answer, citations := formatAskAnswer(stringValue(turn["answer"]), formatChunks(chunks))
	return AskResult{
		ChatID: chatID, SessionID: stringValue(turn["session_id"]), MessageID: stringValue(turn["id"]),
		Answer: answer, Citations: citations,
	}, nil
}

func validateAgenticAsk(ctx context.Context, chat *entity.Chat) error {
	if len(chatDatasetIDs(chat)) == 0 {
		return errors.New("the chat assistant must have a knowledge base for Agentic RAG")
	}
	if !quoteEnabled(nil, chat.PromptConfig) {
		return errors.New("the chat assistant must enable citations for zs-rag_ask")
	}
	return validateChatDatasetAccess(ctx, chat.KBIDs)
}

func lockAgenticAskSession(ctx context.Context, sessionID string) (func(), error) {
	// The lease outlasts the MCP transport's 60-second request budget.
	lease := kvrocks.NewDistributedLock("mcp:ask:session:"+sessionID, "", 2*time.Minute, 0)
	acquired, err := lease.Acquire(ctx)
	if err != nil {
		return nil, errors.New("could not lock the conversation for this turn")
	}
	if !acquired {
		return nil, errors.New("a turn is already running for this session")
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		lease.Release(releaseCtx)
	}, nil
}

func formatAskAnswer(answer string, sources []FormattedChunk) (string, []AskCitation) {
	addCitationChunkURLs(sources, parseCitationBaseURL(os.Getenv("RAGFLOW_PUBLIC_BASE_URL")))
	citations := make([]AskCitation, 0, len(sources))
	numbers := make(map[int]int, len(sources))
	answer = rewriteCitationProse(ExtractVisibleAnswer(answer), externalCanonicalCitation, func(marker string) string {
		index, err := strconv.Atoi(marker[len("[ID:") : len(marker)-1])
		if err != nil || index >= len(sources) || sources[index].ID == "" {
			return ""
		}
		if _, exists := numbers[index]; !exists {
			source := sources[index]
			link := source.ChunkURL
			if link == "" {
				link = stringValue(source.URL)
			}
			number := len(citations) + 1
			numbers[index] = number
			citations = append(citations, AskCitation{
				Number: number, DatasetID: source.DatasetID, DocumentID: source.DocumentID,
				DocumentName: source.DocumentName, ChunkID: source.ID, Excerpt: source.Content, URL: link,
			})
		}
		return "[" + strconv.Itoa(numbers[index]) + "]"
	})
	return strings.TrimSpace(answer), citations
}
