package permission

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"ragflow/internal/entity"
)

func TestEnterpriseDatasetVisibility(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.Tenant{}, &entity.UserTenant{}, &entity.Knowledgebase{}); err != nil {
		t.Fatal(err)
	}
	joined := entity.TenantMembershipStatusJoined
	for _, row := range []any{
		&entity.Tenant{ID: "enterprise", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.Tenant{ID: "other", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.UserTenant{ID: "owner-membership", TenantID: "enterprise", UserID: "owner", Role: string(RoleOwner), Status: &joined},
		&entity.UserTenant{ID: "member-membership", TenantID: "enterprise", UserID: "member", Role: string(RoleNormal), Status: &joined},
		&entity.Knowledgebase{ID: "shared", TenantID: "enterprise", CreatedBy: "owner", Permission: "team", Status: &joined},
		&entity.Knowledgebase{ID: "private", TenantID: "enterprise", CreatedBy: "owner", Permission: "me", Status: &joined},
		&entity.Knowledgebase{ID: "foreign", TenantID: "other", CreatedBy: "owner", Permission: "team", Status: &joined},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	checker := NewDatabaseChecker(db)
	for _, tc := range []struct {
		user, dataset string
		allowed       bool
	}{
		{"member", "shared", true}, {"owner", "private", true},
		{"member", "private", false}, {"member", "foreign", false}, {"outsider", "shared", false},
	} {
		ctx := WithWorkspaceTeam(WithIdentity(t.Context(), tc.user, "enterprise"), "enterprise")
		err := checker.CheckResource(ctx, ResourceRef{Kind: ResourceKindDataset, ID: tc.dataset}, OperationUse)
		if (err == nil) != tc.allowed {
			t.Errorf("user=%s dataset=%s allowed=%t: %v", tc.user, tc.dataset, tc.allowed, err)
		}
	}
}
