//
// Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package permission

import (
	"testing"

	"ragflow/internal/entity"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestEnterpriseWorkspaceResourceAccess(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&entity.Tenant{}, &entity.UserTenant{}, &entity.Chat{}, &entity.ChatSession{}); err != nil {
		t.Fatal(err)
	}
	joined := entity.TenantMembershipStatusJoined
	ownerID := "owner"
	for _, row := range []interface{}{
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.UserTenant{ID: "owner-membership", TenantID: "team", UserID: ownerID, Role: string(RoleOwner), Status: &joined},
		&entity.UserTenant{ID: "member-membership", TenantID: "team", UserID: "member", Role: string(RoleNormal), Status: &joined},
		&entity.Chat{
			ID: "chat", TenantID: "team", Status: &joined, LLMSetting: entity.JSONMap{},
			PromptConfig: entity.JSONMap{}, KBIDs: entity.JSONSlice{}, DoRefer: "1",
		},
		&entity.ChatSession{ID: "session", DialogID: "chat", UserID: &ownerID},
	} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	checker := NewDatabaseChecker(db)
	owner := WithWorkspaceTeam(WithIdentity(t.Context(), ownerID, "team"), "team")
	member := WithWorkspaceTeam(WithIdentity(t.Context(), "member", "team"), "team")
	outsider := WithIdentity(t.Context(), "outsider", "")
	chat := ResourceRef{Kind: ResourceKindChat, ID: "chat"}
	session := ResourceRef{Kind: ResourceKindChatSession, ID: "session"}

	if err = checker.CheckResource(member, chat, OperationUpdate); err != nil {
		t.Fatalf("member cannot edit shared chat: %v", err)
	}
	if err = checker.CheckResource(member, chat, OperationDelete); err == nil {
		t.Fatal("member could delete the shared chat")
	}
	if err = checker.CheckResource(outsider, chat, OperationRead); err == nil {
		t.Fatal("outsider could read the shared chat")
	}
	if err = checker.CheckResource(member, session, OperationRead); err == nil {
		t.Fatal("member could read another user's session")
	}
	if err = checker.CheckResource(owner, session, OperationRead); err != nil {
		t.Fatalf("owner cannot read own session: %v", err)
	}

	scope, err := checker.Scope(member, ScopeQuery{Kind: ResourceKindChat, Operation: OperationRead})
	if err != nil || len(scope.ResourceIDs) != 1 || scope.ResourceIDs[0] != chat.ID {
		t.Fatalf("member chat scope = %+v, %v", scope, err)
	}
	memberID := "member"
	if err = db.Create(&entity.Chat{
		ID: "private-chat", TenantID: "team", UserID: memberID, Permission: "me", Status: &joined,
		LLMSetting: entity.JSONMap{}, PromptConfig: entity.JSONMap{}, KBIDs: entity.JSONSlice{}, DoRefer: "1",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&entity.ChatSession{ID: "private-session", DialogID: "private-chat", UserID: &memberID}).Error; err != nil {
		t.Fatal(err)
	}
	for _, ref := range []ResourceRef{
		{Kind: ResourceKindChat, ID: "private-chat"},
		{Kind: ResourceKindChatSession, ID: "private-session"},
	} {
		if err = checker.CheckResource(member, ref, OperationRead); err != nil {
			t.Fatalf("creator cannot read %v: %v", ref, err)
		}
		if err = checker.CheckResource(owner, ref, OperationRead); err == nil {
			t.Fatalf("workspace owner can read %v", ref)
		}
	}
	scope, err = checker.Scope(owner, ScopeQuery{Kind: ResourceKindChat, Operation: OperationRead})
	if err != nil || len(scope.ResourceIDs) != 1 || scope.ResourceIDs[0] != chat.ID {
		t.Fatalf("workspace owner chat scope = %+v, %v", scope, err)
	}
	if err = db.Model(&entity.UserTenant{}).Where("id = ?", "member-membership").
		Update("status", entity.TenantMembershipStatusRemoved).Error; err != nil {
		t.Fatal(err)
	}
	if err = checker.CheckResource(member, chat, OperationRead); err == nil {
		t.Fatal("removed member retained access")
	}
}
