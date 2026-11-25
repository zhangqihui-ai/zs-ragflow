package service

import (
	"context"
	"sort"
	"strings"

	"ragflow/internal/dao"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"
)

const openAIChatModelPrefix = "zs-chat-"

// OpenAIChatModel identifies a runnable chat assistant in the model catalog.
type OpenAIChatModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
	ChatID  string `json:"chat_id"`
	Name    string `json:"name"`
}

// ListChatModels returns the model catalog for the authenticated API key.
func (s *OpenAIChatService) ListChatModels(ctx context.Context) ([]OpenAIChatModel, error) {
	scope, err := s.chatSvc.permissionChecker.Scope(ctx, permission.ScopeQuery{
		Kind: permission.ResourceKindChat, Operation: permission.OperationRun,
	})
	if err != nil {
		return nil, err
	}
	chats, _, err := s.chatSvc.chatDAO.ListByResourceIDs(ctx, dao.DB, scope.ResourceIDs, nil, 0, 0, nil, "", "", "")
	if err != nil {
		return nil, err
	}
	models := make([]OpenAIChatModel, 0, len(chats))
	for _, chat := range chats {
		if err := validateChatDatasetAccess(ctx, chat.KBIDs); err != nil {
			if permissionresponse.IsPermissionError(err) {
				continue
			}
			return nil, err
		}
		model := OpenAIChatModel{ChatID: chat.ID, Object: "model", OwnedBy: "zs-rag"}
		if chat.Name != nil {
			model.Name = *chat.Name
		}
		if chat.CreateTime != nil {
			model.Created = *chat.CreateTime / 1000
		}
		models = append(models, model)
	}
	assignOpenAIChatModelIDs(models)
	return models, nil
}

func assignOpenAIChatModelIDs(models []OpenAIChatModel) {
	counts := make(map[string]int, len(models))
	for _, model := range models {
		counts[model.Name]++
	}
	for index := range models {
		model := &models[index]
		model.ID = model.Name
		if model.Name == "" || counts[model.Name] > 1 || strings.HasPrefix(model.Name, openAIChatModelPrefix) {
			model.ID = openAIChatModelPrefix + model.ChatID
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
}
