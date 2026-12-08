package service

import (
	"errors"
	"reflect"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestWorkspaceTeamsRequireActiveMembership(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	joined, invited, removed := entity.TenantMembershipStatusJoined, entity.TenantMembershipStatusInvited, entity.TenantMembershipStatusRemoved
	personal, shared := "Personal", "Shared"
	tenants := []entity.Tenant{
		{ID: "me", Name: &personal, Status: &joined},
		{ID: "shared", Name: &shared, Status: &joined},
		{ID: "pending", Status: &joined},
		{ID: "inactive", Status: &removed},
		{ID: "unrelated", Status: &joined},
	}
	if err := db.Create(&tenants).Error; err != nil {
		t.Fatal(err)
	}
	memberships := []entity.UserTenant{
		{ID: "owner", UserID: "me", TenantID: "me", Role: "owner", Status: &joined},
		{ID: "member", UserID: "me", TenantID: "shared", Role: "normal", Status: &joined},
		{ID: "invitation", UserID: "me", TenantID: "pending", Role: "normal", Status: &invited},
		{ID: "inactive-member", UserID: "me", TenantID: "inactive", Role: "normal", Status: &joined},
	}
	if err := db.Create(&memberships).Error; err != nil {
		t.Fatal(err)
	}
	ctx := permission.WithIdentity(t.Context(), "me", "")
	service := NewUserService()
	current, teams, err := service.WorkspaceTeams(ctx)
	want := []WorkspaceTeam{{ID: "me", Name: personal, WorkspaceType: entity.WorkspacePersonal, Role: "owner"}, {ID: "shared", Name: shared, Role: "normal"}}
	if err != nil || current != "me" || !reflect.DeepEqual(teams, want) {
		t.Fatalf("WorkspaceTeams() = %q, %+v, %v, want %q, %+v", current, teams, err, "me", want)
	}
	if err := service.CheckWorkspaceTeam(ctx, "shared"); err != nil {
		t.Fatal(err)
	}
	for _, team := range []string{"pending", "inactive", "unrelated"} {
		if err := service.CheckWorkspaceTeam(ctx, team); !errors.Is(err, permission.ErrMembershipNotFound) {
			t.Errorf("CheckWorkspaceTeam(%q) = %v, want membership error", team, err)
		}
	}
	selected := permission.WithWorkspaceTeam(ctx, "shared")
	current, _, err = service.WorkspaceTeams(selected)
	if err != nil || current != "shared" {
		t.Fatalf("selected workspace = %q, %v, want shared", current, err)
	}
	tenantID, err := requireCurrentTenantID(selected)
	if err != nil || tenantID != "me" {
		t.Fatalf("authenticated tenant = %q, %v, want me", tenantID, err)
	}
}

func TestPersonalWorkspaceSharesResourcesAfterInvitation(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.TenantModelProvider{}, &entity.WorkspaceDepartment{}); err != nil {
		t.Fatal(err)
	}
	tenantID := "owner"
	joined := entity.TenantMembershipStatusJoined
	for _, row := range []any{
		&entity.User{ID: tenantID, Nickname: "Owner", Email: "owner@example.test", IsActive: "1"},
		&entity.User{ID: "guest", Nickname: "Guest", Email: "guest@example.test", IsActive: "1"},
		&entity.Tenant{ID: tenantID, WorkspaceType: entity.WorkspacePersonal, Status: &joined},
		&entity.UserTenant{ID: "owner-row", UserID: tenantID, TenantID: tenantID, Role: TenantRoleOwner, Status: &joined},
		&entity.Knowledgebase{ID: "dataset", TenantID: tenantID, CreatedBy: tenantID, Permission: "team", Status: &joined},
		&entity.UserCanvas{ID: "pipeline", UserID: tenantID, TenantID: &tenantID, CanvasCategory: "dataflow_canvas", Permission: "me"},
		&entity.TenantModelProvider{ID: "provider", TenantID: tenantID, UserID: tenantID, ProviderName: "OpenAI"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewTenantService()
	owner := permission.WithIdentity(t.Context(), tenantID, tenantID)
	guest := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "guest", tenantID), tenantID)
	checker := permission.NewDatabaseChecker(db)
	resources := []permission.ResourceRef{
		{Kind: permission.ResourceKindCanvas, ID: "pipeline"},
		{Kind: permission.ResourceKindDataset, ID: "dataset"},
		{Kind: permission.ResourceKindModelProvider, ID: "provider"},
	}
	if _, code, err := svc.AddMember(owner, tenantID, &AddMemberRequest{Email: "guest@example.test"}); err != nil || code != common.CodeSuccess {
		t.Fatalf("invite member: %v, %v", code, err)
	}
	for _, ref := range resources {
		if err := checker.CheckResource(guest, ref, permission.OperationRead); err == nil {
			t.Fatalf("pending invite gained access to %v", ref)
		}
	}
	if code, err := svc.AcceptInvite(guest, tenantID); err != nil || code != common.CodeSuccess {
		t.Fatalf("accept invite: %v, %v", code, err)
	}
	if err := checkWorkspaceTeam(guest, db, tenantID); err != nil {
		t.Fatalf("joined member cannot select the workspace: %v", err)
	}
	if rows, total, err := svc.ListWorkspaceMembers(guest, tenantID, "", "", 1, 20); err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("list personal workspace members: %v, %d, %v", rows, total, err)
	}
	for _, ref := range resources {
		if err := checker.CheckResource(guest, ref, permission.OperationRead); err != nil {
			t.Fatalf("joined member cannot read %v: %v", ref, err)
		}
		if err := checker.CheckResource(guest, ref, permission.OperationDelete); err == nil {
			t.Fatalf("ordinary member can delete %v", ref)
		}
	}
	if err := checker.CheckResource(guest, resources[2], permission.OperationUpdate); err == nil {
		t.Fatal("ordinary member can change the workspace model provider")
	}
	if _, err := svc.ListWorkspaceDepartments(owner, tenantID); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("list personal workspace departments: %v", err)
	}
	if _, err := svc.SaveWorkspaceDepartment(owner, tenantID, "", "Operations"); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("create personal workspace department: %v", err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, tenantID, nil, []string{"guest"}); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("assign personal workspace department: %v", err)
	}
	if err := svc.SetWorkspaceMemberRole(owner, tenantID, "guest", TenantRoleAdmin); err != nil {
		t.Fatalf("promote personal workspace member: %v", err)
	}
	if code, err := svc.RemoveMember(owner, tenantID, "guest"); err != nil || code != common.CodeSuccess {
		t.Fatalf("remove member: %v, %v", code, err)
	}
	for _, ref := range resources {
		if err := checker.CheckResource(guest, ref, permission.OperationRead); err == nil {
			t.Fatalf("removed member retained access to %v", ref)
		}
	}
}

func TestEnterpriseWorkspaceMembershipAndOwnership(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	service := NewTenantService()
	owner := permission.WithIdentity(t.Context(), "owner", "")
	member := permission.WithIdentity(t.Context(), "member", "")

	workspace, err := service.CreateWorkspace(owner, "  Engineering  ")
	if err != nil {
		t.Fatal(err)
	}
	if workspace.ID == "owner" || workspace.Name != "Engineering" || workspace.WorkspaceType != entity.WorkspaceEnterprise {
		t.Fatalf("unexpected enterprise workspace: %+v", workspace)
	}
	if err := service.RenameWorkspace(member, workspace.ID, "Forbidden"); err == nil {
		t.Fatal("non-member was allowed to rename workspace")
	}
	joined := entity.TenantMembershipStatusJoined
	if err := db.Create(&entity.UserTenant{ID: "member-row", UserID: "member", TenantID: workspace.ID,
		Role: TenantRoleNormal, Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.SetWorkspaceMemberRole(owner, workspace.ID, "member", TenantRoleOwner); err != nil {
		t.Fatal(err)
	}
	if err := service.ArchiveWorkspace(owner, workspace.ID); err == nil {
		t.Fatal("former owner was allowed to archive workspace")
	}
	if err := service.ArchiveWorkspace(member, workspace.ID); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkspaceTeam(member, db, workspace.ID); err == nil {
		t.Fatal("archived workspace was still accessible")
	}
}
