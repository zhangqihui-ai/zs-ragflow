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
	}); err == nil {
		t.Fatal("direct grants must not bypass dataset visibility")
	}
	if err := SetDatasetVisibility(ownerCtx, db, &entity.Knowledgebase{ID: "kb-doc-acl", CreatedBy: "owner", TenantID: "team"}, "team", nil); err != nil {
		t.Fatal(err)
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

func TestDepartmentVisibilityMatchesListAndDocumentAccess(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.WorkspaceDepartment{}, &entity.WorkspaceDepartmentMember{}, &entity.ResourceGrant{}); err != nil {
		t.Fatal(err)
	}
	status := entity.TenantMembershipStatusJoined
	parent, child := "engineering", "backend"
	kb := &entity.Knowledgebase{ID: "kb", TenantID: "org", Name: "Test", CreatedBy: "author", Permission: "me", Status: &status}
	for _, v := range []any{
		&entity.Tenant{ID: "org", WorkspaceType: entity.WorkspaceEnterprise, Status: &status},
		&entity.WorkspaceDepartment{ID: parent, TenantID: "org", Name: parent, NameKey: parent, Path: "/engineering/"},
		&entity.WorkspaceDepartment{ID: child, TenantID: "org", Name: child, NameKey: child, ParentID: &parent, Depth: 2, Path: "/engineering/backend/"},
		kb, &entity.Document{ID: "doc", KbID: "kb", CreatedBy: "author", ParserConfig: entity.JSONMap{}, Status: &status},
	} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	for id, role := range map[string]string{"owner": TenantRoleOwner, "author": TenantRoleNormal, "reader": TenantRoleViewer, "admin": TenantRoleAdmin} {
		m := &entity.UserTenant{ID: id, TenantID: "org", UserID: id, Role: role, Status: &status}
		if id == "author" {
			m.WorkspaceDepartmentID = &parent
		}
		if id == "reader" {
			m.WorkspaceDepartmentID = &child
		}
		if err := db.Create(m).Error; err != nil {
			t.Fatal(err)
		}
	}
	checker := permission.NewDatabaseChecker(db)
	author := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "author", "org"), "org")
	if err := SetDatasetVisibility(author, db, kb, "department", []string{child}); err == nil {
		t.Fatal("author may not select a descendant they do not belong to")
	}
	for _, visibility := range []string{"team", "department", "me"} {
		var ids []string
		if visibility == "department" {
			ids = []string{parent}
		}
		if err := SetDatasetVisibility(author, db, kb, visibility, ids); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(kb).Update("permission", visibility).Error; err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"owner", "author", "reader", "admin", "platform"} {
			ctx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), id, "org"), "org")
			if id == "platform" {
				ctx = permission.WithManagementAccess(ctx, id, "org")
			}
			want := id == "platform" || id == "author" || visibility == "team" || (id == "reader" && visibility == "department")
			for _, ref := range []permission.ResourceRef{{Kind: permission.ResourceKindDataset, ID: "kb"}, {Kind: permission.ResourceKindDocument, ID: "doc"}} {
				err := checker.CheckResource(ctx, ref, permission.OperationRead)
				if (err == nil) != want {
					t.Errorf("%s %s %v want %v: %v", visibility, id, ref, want, err)
				}
				if id == "reader" && checker.CheckResource(ctx, ref, permission.OperationUpdate) == nil {
					t.Fatal("viewer can update")
				}
			}
			scope, err := checker.QueryScope(ctx, permission.ScopeQuery{Kind: permission.ResourceKindDataset, Operation: permission.OperationRead})
			if err != nil {
				t.Fatal(err)
			}
			var count int64
			if err := scope.Apply(db.Model(&entity.Knowledgebase{})).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if (count == 1) != want {
				t.Errorf("list %s %s count %d want %v", visibility, id, count, want)
			}
		}
	}
}

func TestDatasetShareWithImmediateParent(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.WorkspaceDepartment{}, &entity.WorkspaceDepartmentMember{}, &entity.ResourceGrant{}); err != nil {
		t.Fatal(err)
	}
	status := entity.TenantMembershipStatusJoined
	root, parent, child, second := "root", "research", "ai", "operations"
	for _, row := range []any{
		&entity.Tenant{ID: "org", WorkspaceType: entity.WorkspaceEnterprise, Status: &status},
		&entity.WorkspaceDepartment{ID: root, TenantID: "org", NameKey: root},
		&entity.WorkspaceDepartment{ID: parent, TenantID: "org", NameKey: parent, ParentID: &root},
		&entity.WorkspaceDepartment{ID: child, TenantID: "org", NameKey: child, ParentID: &parent},
		&entity.WorkspaceDepartment{ID: "sibling", TenantID: "org", NameKey: "sibling", ParentID: &parent},
		&entity.WorkspaceDepartment{ID: second, TenantID: "org", NameKey: second},
		&entity.WorkspaceDepartment{ID: "ops", TenantID: "org", NameKey: "ops", ParentID: &second},
		&entity.UserTenant{ID: "m", TenantID: "org", UserID: "author", Role: TenantRoleNormal, Status: &status, WorkspaceDepartmentID: &child},
		&entity.WorkspaceDepartmentMember{ID: "extra", TenantID: "org", UserID: "author", DepartmentID: "ops"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "author", "org"), "org")
	kb := &entity.Knowledgebase{ID: "kb", TenantID: "org", CreatedBy: "author", Permission: "department"}
	for _, ids := range [][]string{{child}, {parent, second}, {parent}} {
		if err := SetDatasetVisibility(ctx, db, kb, "department", ids); err != nil {
			t.Fatalf("allowed %v: %v", ids, err)
		}
	}
	for _, id := range []string{root, "sibling", "unknown"} {
		if err := SetDatasetVisibility(ctx, db, kb, "department", []string{parent, id}); err != permission.ErrPermissionDenied {
			t.Fatalf("unexpected result for %s: %v", id, err)
		}
	}
	var ids []string
	if err := db.Model(&entity.ResourceGrant{}).Where("resource_id=? AND subject_type=?", kb.ID, entity.GrantSubjectDepartment).Pluck("subject_id", &ids).Error; err != nil || len(ids) != 1 || ids[0] != parent {
		t.Fatalf("expected only parent grant, got %v: %v", ids, err)
	}
}

func TestEnterpriseOnboardingAndDirectMembership(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.WorkspaceDepartment{}, &entity.WorkspaceDepartmentMember{}); err != nil {
		t.Fatal(err)
	}
	valid := "1"
	for _, id := range []string{"owner", "new", "another"} {
		if err := db.Create(&entity.User{ID: id, Email: id + "@example.org", Nickname: id, Status: &valid, IsActive: "1"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := permission.WithIdentity(t.Context(), "owner", "")
	if id, teams, err := NewUserService().WorkspaceTeams(ctx); err != nil || id != "" || len(teams) != 0 {
		t.Fatalf("empty onboarding %q %v %v", id, teams, err)
	}
	svc := NewTenantService()
	team, err := svc.CreateWorkspace(ctx, "Enterprise", "")
	if err != nil {
		t.Fatal(err)
	}
	if team.StorageQuotaBytes != entity.DefaultWorkspaceQuotaBytes || team.Role != TenantRoleOwner {
		t.Fatalf("unexpected owner or quota: %+v", team)
	}
	ctx = permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "owner", team.ID), team.ID)
	for _, id := range []string{"a", "b"} {
		if err := db.Create(&entity.WorkspaceDepartment{ID: id, TenantID: team.ID, Name: id, NameKey: id, Path: "/" + id + "/"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	req := &AddMemberRequest{Email: "new@example.org", Role: "viewer", DepartmentIDs: []string{"a", "b"}}
	if _, _, err := svc.AddMember(ctx, team.ID, req); err != nil {
		t.Fatal(err)
	}
	var member entity.UserTenant
	if err := db.Take(&member, "tenant_id=? AND user_id=?", team.ID, "new").Error; err != nil || member.Status == nil || *member.Status != valid || member.JoinedAt == nil || member.Role != TenantRoleViewer {
		t.Fatalf("direct join %+v %v", member, err)
	}
	var n int64
	if err := db.Model(&entity.WorkspaceDepartmentMember{}).Where("tenant_id=? AND user_id=?", team.ID, "new").Count(&n).Error; err != nil || n != 2 {
		t.Fatalf("department links %d %v", n, err)
	}
	req.Email = "another@example.org"
	viewer := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "new", team.ID), team.ID)
	if _, _, err := svc.AddMember(viewer, team.ID, req); err == nil {
		t.Fatal("viewer added a member")
	}
	platform := permission.WithManagementAccess(permission.WithIdentity(t.Context(), "operator", team.ID), "operator", team.ID)
	if _, _, err := svc.AddMember(platform, team.ID, req); err != nil {
		t.Fatal(err)
	}
}
