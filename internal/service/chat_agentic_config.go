package service

import (
	"context"

	"ragflow/internal/agentic_rag"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

// GetAgenticRAGConfig previews tools for the chat's saved or draft dataset selection.
func (s *ChatService) GetAgenticRAGConfig(ctx context.Context, chatID string, datasetIDs []string) (*agentic_rag.Settings, error) {
	chat, err := s.getChatForOperation(ctx, chatID, permission.OperationRead)
	if err != nil {
		return nil, err
	}
	override, err := agentic_rag.ParseOverride(chat.PromptConfig["agentic_rag"])
	if err != nil {
		return nil, err
	}
	if datasetIDs == nil {
		for _, raw := range chat.KBIDs {
			if id, ok := raw.(string); ok && id != "" {
				datasetIDs = append(datasetIDs, id)
			}
		}
	}
	kbs, allowed, err := filterAndLoadKBs(ctx, dao.DB, permission.NewDatabaseChecker(dao.DB), s.kbDAO, datasetIDs, permission.OperationUse)
	if err != nil {
		return nil, err
	}
	scope := make([]string, 0, len(kbs))
	tenants := make(map[string]string, len(kbs))
	for i, kb := range kbs {
		ref := permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: datasetIDs[i]}
		if kb == nil || !allowed[ref] {
			continue
		}
		if chat.Permission == string(entity.TenantPermissionTeam) &&
			(kb.TenantID != chat.TenantID || kb.Permission != string(entity.TenantPermissionTeam)) {
			continue
		}
		if _, seen := tenants[kb.ID]; !seen {
			scope = append(scope, kb.ID)
			tenants[kb.ID] = kb.TenantID
		}
	}
	return agentic_rag.GetSettings(agentic_rag.WithDatasetTenants(ctx, tenants), override, scope)
}
