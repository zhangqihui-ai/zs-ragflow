package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

var ErrChatMCPUnpublished = errors.New("MCP endpoint is not published")

// ChatMCPPublication returns the status for a caller allowed to manage the assistant.
func (s *ChatService) ChatMCPPublication(ctx context.Context, chatID string) (bool, error) {
	chat, err := s.getChatForOperation(ctx, chatID, permission.OperationUpdate)
	if err != nil {
		return false, err
	}
	return chat.MCPPublicationID != nil, nil
}

// SetChatMCPPublication changes one assistant's publication independently of its settings.
func (s *ChatService) SetChatMCPPublication(ctx context.Context, chatID string, published bool) (bool, error) {
	if _, err := s.getChatForOperation(ctx, chatID, permission.OperationUpdate); err != nil {
		return false, err
	}
	query := dao.DB.WithContext(ctx).Model(&entity.Chat{}).Where("id = ? AND status = ?", chatID, string(entity.StatusValid))
	var err error
	if published {
		err = query.Where("mcp_publication_id IS NULL").UpdateColumn("mcp_publication_id", common.GenerateToken()).Error
	} else {
		err = query.UpdateColumn("mcp_publication_id", nil).Error
	}
	if err != nil {
		return false, err
	}
	return s.ChatMCPPublication(ctx, chatID)
}

// PublishedChatMCP describes an assistant and the caller's conversation scope.
type PublishedChatMCP struct {
	Name         string
	Description  string
	SessionScope string
}

// ResolvePublishedChatMCP verifies invocation permission for the current publication.
func (s *ChatService) ResolvePublishedChatMCP(ctx context.Context, chatID, apiKey string) (PublishedChatMCP, error) {
	chat, err := s.getChatForOperation(ctx, chatID, permission.OperationRun)
	if err != nil {
		return PublishedChatMCP{}, err
	}
	if chat.MCPPublicationID == nil {
		return PublishedChatMCP{}, ErrChatMCPUnpublished
	}
	sum := sha256.Sum256([]byte(*chat.MCPPublicationID + ":" +
		permission.UserIDFromContext(ctx) + ":" + permission.TenantIDFromContext(ctx) + ":" + apiKey))
	return PublishedChatMCP{
		Name:         ptrStringValue(chat.Name),
		Description:  ptrStringValue(chat.Description),
		SessionScope: hex.EncodeToString(sum[:]),
	}, nil
}
