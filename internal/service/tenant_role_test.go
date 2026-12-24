package service

import (
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestTenantCustomRoleLifecycleAndCeiling(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.TenantRole{}, &entity.TenantRolePermission{}); err != nil {
		t.Fatal(err)
	}
	joined := entity.TenantMembershipStatusJoined
	for _, row := range []interface{}{
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.UserTenant{ID: "ut-owner", TenantID: "team", UserID: "owner", Role: TenantRoleOwner, Status: &joined},
		&entity.UserTenant{ID: "ut-admin", TenantID: "team", UserID: "admin", Role: TenantRoleAdmin, Status: &joined},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	svc := NewTenantService()
	ownerCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "owner", "team"), "team")
	adminCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "admin", "team"), "team")

	// Admin cannot create an admin-based custom role (requires owner).
	if _, err := svc.CreateTenantRole(adminCtx, "team", SaveTenantRoleInput{
		Name: "SubAdmin", BaseRole: TenantRoleAdmin,
	}); err == nil {
		t.Fatal("admin created an admin-tier custom role")
	}

	// Create a viewer-based role attempting to request Write+Share on dataset and Read on audit:
	// platform ceiling must clamp dataset to Enable|Read and audit to 0!
	full := entity.FeatureActionEnable | entity.FeatureActionRead | entity.FeatureActionWrite | entity.FeatureActionShare
	role, err := svc.CreateTenantRole(ownerCtx, "team", SaveTenantRoleInput{
		Name:        "External Auditor",
		BaseRole:    TenantRoleViewer,
		Description: "Read-only external collaborator",
		Permissions: []TenantRolePermissionItem{
			{Feature: "dataset", ActionMask: full},
			{Feature: "audit", ActionMask: full},
		},
	})
	if err != nil {
		t.Fatalf("CreateTenantRole failed: %v", err)
	}
	for _, p := range role.Permissions {
		if p.Feature == "dataset" && p.ActionMask != (entity.FeatureActionEnable|entity.FeatureActionRead) {
			t.Fatalf("viewer ceiling not applied to dataset: got %d", p.ActionMask)
		}
		if p.Feature == "audit" && p.ActionMask != 0 {
			t.Fatalf("viewer ceiling not applied to audit: got %d", p.ActionMask)
		}
	}

	if err := svc.DeleteTenantRole(ownerCtx, "team", role.ID); err != nil {
		t.Fatalf("DeleteTenantRole failed: %v", err)
	}
}

func TestCustomRoleAssignmentEnforcementAndDefaultInvite(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(
		&entity.TenantRole{},
		&entity.TenantRolePermission{},
		&entity.ResourceGrant{},
		&entity.WorkspaceDepartment{},
		&entity.WorkspaceDepartmentMember{},
		&entity.Knowledgebase{},
	); err != nil {
		t.Fatal(err)
	}

	joined := entity.TenantMembershipStatusJoined
	for _, row := range []interface{}{
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined, InviteEnabled: true},
		&entity.User{ID: "owner", Email: "owner@example.com", Nickname: "Owner", IsActive: "1", Status: &joined},
		&entity.User{ID: "member", Email: "member@example.com", Nickname: "Member", IsActive: "1", Status: &joined},
		&entity.User{ID: "invitee", Email: "invitee@example.com", Nickname: "Invitee", IsActive: "1", Status: &joined},
		&entity.UserTenant{ID: "ut-owner", TenantID: "team", UserID: "owner", Role: TenantRoleOwner, Status: &joined},
		&entity.UserTenant{ID: "ut-member", TenantID: "team", UserID: "member", Role: TenantRoleNormal, Status: &joined},
		&entity.Knowledgebase{ID: "kb-1", TenantID: "team", Name: "KB 1", CreatedBy: "owner", Permission: "team", Status: &joined},
		&entity.ResourceGrant{
			ID: "g-1", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-1",
			SubjectType: entity.GrantSubjectUser, SubjectID: "member", PermissionMask: permission.ResourcePermissionManage, GrantedBy: "owner",
		},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	svc := NewTenantService()
	ownerCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "owner", "team"), "team")
	memberCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "member", "team"), "team")

	isDef := true
	role, err := svc.CreateTenantRole(ownerCtx, "team", SaveTenantRoleInput{
		Name:      "Restricted Editor",
		BaseRole:  TenantRoleNormal,
		IsDefault: &isDef,
		Permissions: []TenantRolePermissionItem{
			{Feature: "dataset", ActionMask: entity.FeatureActionEnable | entity.FeatureActionRead}, // no Write, no Share
			{Feature: "chat", ActionMask: 0},                                                       // module disabled
			{Feature: "document", ActionMask: entity.FeatureActionEnable | entity.FeatureActionRead | entity.FeatureActionWrite},
		},
	})
	if err != nil {
		t.Fatalf("CreateTenantRole failed: %v", err)
	}

	// Assign custom role to member.
	if err := svc.SetWorkspaceMemberRole(ownerCtx, "team", "member", role.ID); err != nil {
		t.Fatalf("SetWorkspaceMemberRole(custom role) failed: %v", err)
	}

	// Cannot delete custom role while bound to a member.
	if err := svc.DeleteTenantRole(ownerCtx, "team", role.ID); err == nil {
		t.Fatal("expected DeleteTenantRole to fail while bound")
	}

	// ListWorkspaceMembers should expose RoleName and BaseRole and allow filtering by custom role ID.
	members, total, err := svc.ListWorkspaceMembers(ownerCtx, "team", WorkspaceMemberFilter{Role: role.ID}, 1, 20)
	if err != nil {
		t.Fatalf("ListWorkspaceMembers failed: %v", err)
	}
	if total != 1 || len(members) != 1 || members[0].Role != role.ID || members[0].RoleName != "Restricted Editor" || members[0].BaseRole != TenantRoleNormal {
		t.Fatalf("unexpected filtered members: total=%d members=%+v", total, members)
	}

	// CheckFeature must enforce custom role permissions.
	checker := permission.NewDatabaseChecker(db)
	if err := checker.CheckFeature(memberCtx, "dataset", permission.ActionRead); err != nil {
		t.Fatalf("dataset read should be allowed: %v", err)
	}
	if err := checker.CheckFeature(memberCtx, "dataset", permission.ActionWrite); err == nil {
		t.Fatal("dataset write should be denied by custom role")
	}
	if err := checker.CheckFeature(memberCtx, "dataset", permission.ActionShare); err == nil {
		t.Fatal("dataset share should be denied by custom role")
	}
	if err := checker.CheckFeature(memberCtx, "chat", permission.ActionRead); err == nil {
		t.Fatal("disabled chat module should deny read")
	}
	if err := checker.CheckFeature(memberCtx, "document", permission.ActionWrite); err != nil {
		t.Fatalf("document write should be allowed: %v", err)
	}

	// UpsertResourceGrants must be blocked when custom role lacks dataset Share permission.
	if err := svc.UpsertResourceGrants(memberCtx, "team", UpsertResourceGrantsInput{
		ResourceKind: "dataset",
		ResourceID:   "kb-1",
		Grants: []UpsertResourceGrantEntry{
			{SubjectType: entity.GrantSubjectTenant, SubjectID: "team", PermissionMask: permission.ResourcePermissionRead},
		},
	}); err == nil {
		t.Fatal("expected UpsertResourceGrants to be denied without dataset Share feature permission")
	}

	// Enrolling without explicit role should apply the default custom role immediately.
	if _, _, err := svc.AddMember(ownerCtx, "team", &AddMemberRequest{Email: "invitee@example.com"}); err != nil {
		t.Fatalf("AddMember failed: %v", err)
	}
	var accepted entity.UserTenant
	if err := db.Where("tenant_id = ? AND user_id = ?", "team", "invitee").Take(&accepted).Error; err != nil {
		t.Fatal(err)
	}
	if accepted.Role != role.ID {
		t.Fatalf("expected enrolled member to receive default custom role %q, got %q", role.ID, accepted.Role)
	}
}

func TestMemberRemovalAndDepartmentDeletionCleanUpResourceGrants(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(
		&entity.TenantRole{},
		&entity.TenantRolePermission{},
		&entity.ResourceGrant{},
		&entity.WorkspaceDepartment{},
		&entity.WorkspaceDepartmentMember{},
		&entity.Knowledgebase{},
	); err != nil {
		t.Fatal(err)
	}

	joined := entity.TenantMembershipStatusJoined
	for _, row := range []interface{}{
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined, InviteEnabled: true},
		&entity.User{ID: "owner", Email: "owner@example.com", Nickname: "Owner", IsActive: "1", Status: &joined},
		&entity.User{ID: "member", Email: "member@example.com", Nickname: "Member", IsActive: "1", Status: &joined},
		&entity.UserTenant{ID: "ut-owner", TenantID: "team", UserID: "owner", Role: TenantRoleOwner, Status: &joined},
		&entity.UserTenant{ID: "ut-member", TenantID: "team", UserID: "member", Role: TenantRoleNormal, Status: &joined},
		&entity.WorkspaceDepartment{ID: "dept-1", TenantID: "team", Name: "TempGroup", NameKey: "tempgroup", Path: "/dept-1/", Depth: 1},
		&entity.Knowledgebase{ID: "kb-team", TenantID: "team", Name: "Team KB", CreatedBy: "owner", Permission: "team", Status: &joined},
		&entity.Knowledgebase{ID: "kb-priv", TenantID: "team", Name: "Member Private", CreatedBy: "member", Permission: "me", Status: &joined},
		&entity.ResourceGrant{
			ID: "g-team-owner", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-team",
			SubjectType: entity.GrantSubjectUser, SubjectID: "owner", PermissionMask: permission.ResourcePermissionOwner, GrantedBy: "owner",
		},
		&entity.ResourceGrant{
			ID: "g-team-member", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-team",
			SubjectType: entity.GrantSubjectUser, SubjectID: "member", PermissionMask: permission.ResourcePermissionManage, GrantedBy: "owner",
		},
		&entity.ResourceGrant{
			ID: "g-team-dept", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-team",
			SubjectType: entity.GrantSubjectDepartment, SubjectID: "dept-1", PermissionMask: permission.ResourcePermissionWrite, GrantedBy: "owner",
		},
		&entity.ResourceGrant{
			ID: "g-priv-member", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-priv",
			SubjectType: entity.GrantSubjectUser, SubjectID: "member", PermissionMask: permission.ResourcePermissionOwner, GrantedBy: "member",
		},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	svc := NewTenantService()
	ownerCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "owner", "team"), "team")
	memberCtx := permission.WithWorkspaceTeam(permission.WithIdentity(t.Context(), "member", "team"), "team")

	// Admin removal details should report private dataset count, explicit grant count, and eligible recipients.
	details, err := svc.WorkspaceMemberRemovalDetails(ownerCtx, "team", "member")
	if err != nil {
		t.Fatalf("WorkspaceMemberRemovalDetails failed: %v", err)
	}
	if details.PrivateDatasetCount != 1 || details.GrantCount != 2 || len(details.Recipients) != 1 || details.Recipients[0].UserID != "owner" {
		t.Fatalf("unexpected removal details: %+v", details)
	}

	// Removing member without recipient fails when member owns a private dataset.
	if _, err := svc.RemoveMember(ownerCtx, "team", "member", ""); err == nil {
		t.Fatal("expected RemoveMember without recipient to fail")
	}

	// Removing member with recipient transfers private dataset and revokes all user resource_grant rows.
	if _, err := svc.RemoveMember(ownerCtx, "team", "member", "owner"); err != nil {
		t.Fatalf("RemoveMember with recipient failed: %v", err)
	}
	var remainingUserGrants int64
	if err := db.Model(&entity.ResourceGrant{}).
		Where("tenant_id = ? AND subject_type = ? AND subject_id = ?", "team", entity.GrantSubjectUser, "member").
		Count(&remainingUserGrants).Error; err != nil {
		t.Fatal(err)
	}
	if remainingUserGrants != 0 {
		t.Fatalf("expected 0 remaining user grants after removal, got %d", remainingUserGrants)
	}

	// Re-enroll member as viewer: old Manage grant on kb-team must NOT resurrect!
	if _, _, err := svc.AddMember(ownerCtx, "team", &AddMemberRequest{Email: "member@example.com", Role: TenantRoleViewer}); err != nil {
		t.Fatalf("re-enroll failed: %v", err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(memberCtx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: "kb-team"}, permission.OperationRead); err == nil {
		t.Fatal("re-enrolled member resurrected old grant on kb-team")
	}

	// Active department grant blocks deletion; once expired, deleting department cleans up stale grant rows.
	if err := svc.DeleteWorkspaceDepartment(ownerCtx, "team", "dept-1"); err == nil {
		t.Fatal("expected active department grant to block deletion")
	}
	expiredAt := int64(1)
	if err := db.Model(&entity.ResourceGrant{}).Where("id = ?", "g-team-dept").Update("expires_at", expiredAt).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(ownerCtx, "team", "dept-1"); err != nil {
		t.Fatalf("DeleteWorkspaceDepartment failed: %v", err)
	}
	var remainingDeptGrants int64
	if err := db.Model(&entity.ResourceGrant{}).
		Where("tenant_id = ? AND subject_type = ? AND subject_id = ?", "team", entity.GrantSubjectDepartment, "dept-1").
		Count(&remainingDeptGrants).Error; err != nil {
		t.Fatal(err)
	}
	if remainingDeptGrants != 0 {
		t.Fatalf("expected 0 remaining department grants after deletion, got %d", remainingDeptGrants)
	}
}
