package dao

import (
	"testing"

	"ragflow/internal/entity"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestMigrateEnterprisePermissionsIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&entity.Tenant{},
		&entity.UserTenant{},
		&entity.WorkspaceDepartment{},
		&entity.WorkspaceDepartmentMember{},
		&entity.TenantRole{},
		&entity.TenantRolePermission{},
		&entity.ResourceGrant{},
		&entity.Knowledgebase{},
	); err != nil {
		t.Fatal(err)
	}

	valid := string(entity.StatusValid)
	rootID := "dept-root"
	childID := "dept-child"
	for _, row := range []interface{}{
		&entity.Tenant{ID: "t1", WorkspaceType: entity.WorkspaceEnterprise, Status: &valid},
		&entity.WorkspaceDepartment{ID: rootID, TenantID: "t1", Name: "R&D", NameKey: "r&d"},
		&entity.WorkspaceDepartment{ID: childID, TenantID: "t1", Name: "Platform", NameKey: "platform", ParentID: &rootID},
		&entity.UserTenant{ID: "ut1", TenantID: "t1", UserID: "u1", Role: "owner", Status: &valid, WorkspaceDepartmentID: &childID},
		&entity.Knowledgebase{ID: "kb-team", TenantID: "t1", Name: "TeamKB", CreatedBy: "u1", Permission: "team", Status: &valid},
		&entity.Knowledgebase{ID: "kb-me", TenantID: "t1", Name: "PrivateKB", CreatedBy: "u1", Permission: "me", Status: &valid},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	for run := 1; run <= 2; run++ {
		if err := MigrateEnterprisePermissions(t.Context(), db); err != nil {
			t.Fatalf("run %d failed: %v", run, err)
		}
	}

	var child entity.WorkspaceDepartment
	if err := db.Where("id = ?", childID).Take(&child).Error; err != nil {
		t.Fatal(err)
	}
	if child.Path != "/dept-root/dept-child/" || child.Depth != 2 || child.Kind != entity.DepartmentKindDepartment {
		t.Fatalf("unexpected child department after migration: %+v", child)
	}

	var memberCount int64
	if err := db.Model(&entity.WorkspaceDepartmentMember{}).Count(&memberCount).Error; err != nil || memberCount != 1 {
		t.Fatalf("expected 1 department member row, got %d, err=%v", memberCount, err)
	}

	var roleCount int64
	if err := db.Model(&entity.TenantRole{}).Where("tenant_id = ?", "t1").Count(&roleCount).Error; err != nil || roleCount != 4 {
		t.Fatalf("expected 4 builtin roles, got %d, err=%v", roleCount, err)
	}

	var teamGrants []entity.ResourceGrant
	if err := db.Where("resource_id = ?", "kb-team").Order("subject_type").Find(&teamGrants).Error; err != nil {
		t.Fatal(err)
	}
	if len(teamGrants) != 2 {
		t.Fatalf("expected 2 grants for team kb (tenant+user), got %d", len(teamGrants))
	}

	var privateGrants []entity.ResourceGrant
	if err := db.Where("resource_id = ?", "kb-me").Find(&privateGrants).Error; err != nil {
		t.Fatal(err)
	}
	if len(privateGrants) != 1 || privateGrants[0].SubjectType != entity.GrantSubjectUser || privateGrants[0].PermissionMask != backfillResourcePermissionOwner {
		t.Fatalf("unexpected private kb grants: %+v", privateGrants)
	}
}
