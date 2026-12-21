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
