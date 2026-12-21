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
	if err := db.AutoMigrate(&entity.WorkspaceDepartment{}); err != nil {
		t.Fatal(err)
	}
	joined, invited, removed := entity.TenantMembershipStatusJoined, entity.TenantMembershipStatusInvited, entity.TenantMembershipStatusRemoved
	personal, shared := "Personal", "Shared"
	departmentID := "engineering"
	tenants := []entity.Tenant{
		{ID: "me", Name: &personal, Status: &joined},
		{ID: "shared", Name: &shared, Status: &joined, WorkspaceType: entity.WorkspaceEnterprise},
		{ID: "pending", Status: &joined},
		{ID: "inactive", Status: &removed},
		{ID: "unrelated", Status: &joined},
	}
	if err := db.Create(&tenants).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.WorkspaceDepartment{ID: departmentID, TenantID: "shared", Name: "技术部", NameKey: "技术部"}).Error; err != nil {
		t.Fatal(err)
	}
	memberships := []entity.UserTenant{
		{ID: "owner", UserID: "me", TenantID: "me", Role: "owner", Status: &joined},
		{ID: "member", UserID: "me", TenantID: "shared", Role: "normal", Status: &joined, WorkspaceDepartmentID: &departmentID},
		{ID: "invitation", UserID: "me", TenantID: "pending", Role: "normal", Status: &invited},
		{ID: "inactive-member", UserID: "me", TenantID: "inactive", Role: "normal", Status: &joined},
	}
	if err := db.Create(&memberships).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.Knowledgebase{ID: "private", Name: "私有库", TenantID: "shared",
		CreatedBy: "other", Permission: "me", Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.Document{ID: "doc", KbID: "private", Size: 1234, ParserConfig: entity.JSONMap{}}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := permission.WithIdentity(t.Context(), "me", "")
	service := NewUserService()
	current, teams, err := service.WorkspaceTeams(ctx)
	want := []WorkspaceTeam{
		{ID: "me", Name: personal, WorkspaceType: entity.WorkspacePersonal, Role: "owner", MemberCount: 1, StorageQuotaBytes: entity.DefaultWorkspaceQuotaBytes, CreateTime: tenants[0].CreateTime},
		{ID: "shared", Name: shared, WorkspaceType: entity.WorkspaceEnterprise, Role: "normal", DepartmentName: "技术部", MemberCount: 1, StorageQuotaBytes: entity.DefaultWorkspaceQuotaBytes, CreateTime: tenants[1].CreateTime, StorageUsedBytes: 1234, DatasetCount: 1},
	}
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
	if rows, total, err := svc.ListWorkspaceMembers(guest, tenantID, WorkspaceMemberFilter{Keywords: "", DepartmentID: ""}, 1, 20); err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("list personal workspace members: %v, %d, %v", rows, total, err)
	}
	for _, ref := range resources {
		if err := checker.CheckResource(guest, ref, permission.OperationRead); err != nil {
			t.Fatalf("joined member cannot read %v: %v", ref, err)
		}
		if err := checker.CheckResource(guest, ref, permission.OperationDelete); !errors.Is(err, permission.ErrPermissionDenied) {
			t.Fatalf("editor delete permission for %v: %v", ref, err)
		}
		if ref.Kind == permission.ResourceKindDataset {
			if err := checker.CheckResource(guest, ref, permission.OperationDeleteContent); err != nil {
				t.Fatalf("editor cannot delete shared dataset content: %v", err)
			}
		}
	}
	if err := checker.CheckResource(guest, resources[2], permission.OperationUpdate); err == nil {
		t.Fatal("ordinary member can change the workspace model provider")
	}
	if _, err := svc.ListWorkspaceDepartments(owner, tenantID); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("list personal workspace departments: %v", err)
	}
	if _, err := svc.SaveWorkspaceDepartment(owner, tenantID, "", DepartmentInput{Name: "Operations"}); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("create personal workspace department: %v", err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, tenantID, nil, []string{"guest"}, nil); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("assign personal workspace department: %v", err)
	}
	if err := svc.SetWorkspaceMemberRole(owner, tenantID, "guest", TenantRoleViewer); err != nil {
		t.Fatal(err)
	}
	for _, ref := range resources {
		if err := checker.CheckResource(guest, ref, permission.OperationRead); err != nil {
			t.Fatal(err)
		}
		for _, op := range []permission.Operation{permission.OperationDelete, permission.OperationUpdate, permission.OperationShare} {
			if err := checker.CheckResource(guest, ref, op); err == nil {
				t.Fatalf("viewer allowed %s %v", op, ref)
			}
		}
	}
	if err := svc.SetWorkspaceMemberRole(owner, tenantID, "guest", TenantRoleAdmin); err != nil {
		t.Fatalf("promote personal workspace member: %v", err)
	}
	if code, err := svc.RemoveMember(owner, tenantID, "guest", ""); err != nil || code != common.CodeSuccess {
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

	workspace, err := service.CreateWorkspace(owner, "  Engineering  ", "研发资料")
	if err != nil {
		t.Fatal(err)
	}
	if workspace.ID == "owner" || workspace.Name != "Engineering" || workspace.WorkspaceType != entity.WorkspaceEnterprise {
		t.Fatalf("unexpected enterprise workspace: %+v", workspace)
	}
	newName := "Forbidden"
	if err := service.UpdateWorkspace(member, workspace.ID, &newName, nil); err == nil {
		t.Fatal("non-member was allowed to rename workspace")
	}
	joined := entity.TenantMembershipStatusJoined
	notSuper := false
	for _, u := range []*entity.User{
		{ID: "owner", Nickname: "Owner", Email: "owner@example.test", IsActive: "1", Status: &joined, IsSuperuser: &notSuper},
		{ID: "member", Nickname: "Member", Email: "member@example.test", IsActive: "1", Status: &joined, IsSuperuser: &notSuper},
	} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&entity.UserTenant{ID: "member-row", UserID: "member", TenantID: workspace.ID,
		Role: TenantRoleNormal, Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.SetWorkspaceStorageQuota(member, workspace.ID, 20); err == nil {
		t.Fatal("ordinary member changed the storage quota")
	}
	if err := service.SetWorkspaceStorageQuota(owner, workspace.ID, 20); err == nil {
		t.Fatal("non-superuser workspace owner changed the storage quota")
	}
	isSuper := true
	if err := db.Model(&entity.User{}).Where("id = ?", "owner").Update("is_superuser", &isSuper).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.SetWorkspaceStorageQuota(owner, workspace.ID, 20); err != nil {
		t.Fatalf("platform superuser could not change the storage quota: %v", err)
	}
	if err := service.SetWorkspaceMemberRole(owner, workspace.ID, "member", TenantRoleOwner); err != nil {
		t.Fatal(err)
	}
	if err := service.ArchiveWorkspace(owner, workspace.ID); err == nil {
		t.Fatal("former owner was allowed to archive workspace")
	}
	if err := db.Create(&entity.Knowledgebase{ID: "private", Name: "私有库", TenantID: workspace.ID, CreatedBy: "owner", Permission: "me", Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	var conflict *common.CodedError
	if err := service.ArchiveWorkspace(member, workspace.ID); !errors.As(err, &conflict) || conflict.Code != common.CodeConflict {
		t.Fatalf("archive with a private empty dataset: %v", err)
	}
	if err := db.Delete(&entity.Knowledgebase{}, "id = ?", "private").Error; err != nil {
		t.Fatal(err)
	}
	if err := service.ArchiveWorkspace(member, workspace.ID); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkspaceTeam(member, db, workspace.ID); err == nil {
		t.Fatal("archived workspace was still accessible")
	}
}
