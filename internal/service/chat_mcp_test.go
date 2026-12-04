package service

import (
	"errors"
	"testing"

	"ragflow/internal/dao"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

func TestChatMCPPublicationAndSessionIsolation(t *testing.T) {
	db := setupChatListTestDB(t)
	if err := db.AutoMigrate(&entity.ChatSession{}, &entity.ConversationMessage{}); err != nil {
		t.Fatal(err)
	}
	createChatListTestChat(t, db, "chat-1", "user-1", "Assistant")
	svc := NewChatService()
	ctx := serviceTestContext(t, "user-1", "user-1")
	chatID := "chat-1"

	if _, err := svc.ResolvePublishedChatMCP(ctx, chatID, "key-a"); !errors.Is(err, ErrChatMCPUnpublished) {
		t.Fatalf("unpublished endpoint returned %v", err)
	}
	if published, err := svc.SetChatMCPPublication(ctx, chatID, true); err != nil || !published {
		t.Fatalf("publish returned %v, %v", published, err)
	}
	scopeFor := func(key string) string {
		t.Helper()
		publication, err := svc.ResolvePublishedChatMCP(ctx, chatID, key)
		if err != nil || publication.SessionScope == "" {
			t.Fatalf("scope=%q, error=%v", publication.SessionScope, err)
		}
		return publication.SessionScope
	}
	firstScope := scopeFor("key-a")
	if other := scopeFor("key-b"); other == firstScope {
		t.Fatal("API keys share a session scope")
	}
	if published, err := svc.SetChatMCPPublication(ctx, chatID, true); err != nil || !published || scopeFor("key-a") != firstScope {
		t.Fatalf("publish retry changed the active publication: %v, %v", published, err)
	}
	name, description := "水浒传", "覆盖梁山人物及原文"
	if err := db.Model(&entity.Chat{}).Where("id = ?", chatID).Updates(map[string]interface{}{
		"name": name, "description": description,
	}).Error; err != nil {
		t.Fatal(err)
	}
	publication, err := svc.ResolvePublishedChatMCP(ctx, chatID, "key-a")
	if err != nil || publication.Name != name || publication.Description != description || publication.SessionScope != firstScope {
		t.Fatalf("updated publication=%+v, error=%v", publication, err)
	}
	sessions := dao.NewChatSessionDAO()
	for _, session := range []entity.ChatSession{
		{ID: "ordinary", DialogID: chatID},
		{ID: "external", DialogID: chatID, MCPScope: &firstScope},
	} {
		if err := db.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sessions.GetByID(ctx, db, "external"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("ordinary lookup returned external session: %v", err)
	}
	if _, err := sessions.GetByID(dao.WithMCPSessionScope(ctx, firstScope), db, "ordinary"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("MCP lookup returned ordinary session: %v", err)
	}
	if _, err := sessions.GetBySessionIDAndChatID(dao.WithMCPSessionScope(ctx, firstScope), db, "external", chatID); err != nil {
		t.Fatalf("current publication lost its own session: %v", err)
	}
	if published, err := svc.SetChatMCPPublication(ctx, chatID, false); err != nil || published {
		t.Fatalf("revoke returned %v, %v", published, err)
	}
	if _, err := svc.ResolvePublishedChatMCP(ctx, chatID, "key-a"); !errors.Is(err, ErrChatMCPUnpublished) {
		t.Fatalf("revoked endpoint returned %v", err)
	}
	if published, err := svc.SetChatMCPPublication(ctx, chatID, true); err != nil || !published {
		t.Fatalf("republish returned %v, %v", published, err)
	}
	if _, err := sessions.GetByID(dao.WithMCPSessionScope(ctx, scopeFor("key-a")), db, "external"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("republished endpoint accepted an old session: %v", err)
	}
}
