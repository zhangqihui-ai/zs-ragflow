package service

import (
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestResourceGrantCRUDDocumentACLAndForcedOffboarding(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(
		&entity.WorkspaceDepartment{},
		&entity.WorkspaceDepartmentMember{},
		&entity.ResourceGrant{},
	); err != nil {
		t.Fatal(err)
	}

	joined := entity.TenantMembershipStatusJoined
	for _, row := range []interface{}{
		&entity.User{ID: "owner", Nickname: "Owner", Email: "owner@test.local", IsActive: "1", Status: &joined},
		&entity.User{ID: "alice", Nickname: "Alice", Email: "alice@test.local", IsActive: "1", Status: &joined},
		&entity.User{ID: "bob", Nickname: "Bob", Email: "bob@test.local", IsActive: "1", Status: &joined},
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.UserTenant{ID: "ut-owner", TenantID: "team", UserID: "owner", Role: TenantRoleOwner, Status: &joined},
		&entity.UserTenant{ID: "ut-alice", TenantID: "team", UserID: "alice", Role: TenantRoleNormal, Status: &joined},
		&entity.UserTenant{ID: "ut-bob", TenantID: "team", UserID: "bob", Role: TenantRoleNormal, Status: &joined},
		&entity.Knowledgebase{ID: "kb-doc-acl", TenantID: "team", Name: "DocACL", CreatedBy: "owner", Permission: "team", ACLMode: entity.DatasetACLModeDocument, Status: &joined},
		&entity.Knowledgebase{ID: "kb-alice-priv", TenantID: "team", Name: "AlicePrivate", CreatedBy: "alice", Permission: "me", Status: &joined},
		&entity.Document{ID: "doc-1", KbID: "kb-doc-acl", CreatedBy: "owner", ParserConfig: entity.JSONMap{}, Status: &joined},
		&entity.Document{ID: "doc-2", KbID: "kb-doc-acl", CreatedBy: "owner", ParserConfig: entity.JSONMap{}, Status: &joined},
		&entity.ResourceGrant{ID: "g-own", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-doc-acl", SubjectType: entity.GrantSubjectUser, SubjectID: "owner", PermissionMask: permission.ResourcePermissionOwner, GrantedBy: "owner"},
		&entity.ResourceGrant{ID: "g-alice-own", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-alice-priv", SubjectType: entity.GrantSubjectUser, SubjectID: "alice", PermissionMask: permission.ResourcePermissionOwner, GrantedBy: "alice"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	svc := NewTenantService()
	ownerCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "owner", "team"), "team")
	aliceCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "alice", "team"), "team")
	bobCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "bob", "team"), "team")

	// Grant Alice Write on kb-doc-acl, and Read-only directly on doc-1.
	if err := svc.UpsertResourceGrants(ownerCtx, "team", UpsertResourceGrantsInput{
		ResourceKind: "dataset",
		ResourceID:   "kb-doc-acl",
		Grants: []UpsertResourceGrantEntry{
			{SubjectType: entity.GrantSubjectUser, SubjectID: "alice", PermissionMask: permission.ResourcePermissionWrite},
		},
	}); err != nil {
		t.Fatalf("upsert dataset grant: %v", err)
	}
	if err := svc.UpsertResourceGrants(ownerCtx, "team", UpsertResourceGrantsInput{
		ResourceKind: "document",
		ResourceID:   "doc-1",
		Grants: []UpsertResourceGrantEntry{
			{SubjectType: entity.GrantSubjectUser, SubjectID: "alice", PermissionMask: permission.ResourcePermissionRead},
		},
	}); err != nil {
		t.Fatalf("upsert document grant: %v", err)
	}

	// In document ACL mode, Alice can Read doc-1, cannot Update/Download doc-1, and cannot Read doc-2.
	if err := CheckDocumentAccess(aliceCtx, "doc-1", "kb-doc-acl", permission.OperationRead); err != nil {
		t.Fatalf("alice should read explicitly granted doc-1: %v", err)
	}
	if err := CheckDocumentAccess(aliceCtx, "doc-1", "kb-doc-acl", permission.OperationUpdate); err == nil {
		t.Fatal("alice with read-only document grant should not pass update/download check")
	}
	if err := CheckDocumentAccess(aliceCtx, "doc-2", "kb-doc-acl", permission.OperationRead); err == nil {
		t.Fatal("alice should not read ungranted doc-2 in document ACL mode")
	}

	// Admin forced offboarding: removing Alice without recipient fails with Conflict,
	// removing Alice WITH recipient Bob succeeds and atomically transfers kb-alice-priv to Bob.
	if code, err := svc.RemoveMember(ownerCtx, "team", "alice", ""); err == nil || code != common.CodeConflict {
		t.Fatalf("expected conflict removing alice without recipient, got code=%v err=%v", code, err)
	}
	if code, err := svc.RemoveMember(ownerCtx, "team", "alice", "bob"); err != nil || code != common.CodeSuccess {
		t.Fatalf("forced offboarding transfer failed: code=%v err=%v", code, err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(bobCtx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: "kb-alice-priv"}, permission.OperationDelete); err != nil {
		t.Fatalf("bob should own transferred private dataset: %v", err)
	}
}
