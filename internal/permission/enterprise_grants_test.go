package permission

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ragflow/internal/entity"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestEnterpriseResourceGrantAndNestedDepartmentACL(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&entity.Tenant{},
		&entity.UserTenant{},
		&entity.WorkspaceDepartment{},
		&entity.WorkspaceDepartmentMember{},
		&entity.ResourceGrant{},
		&entity.Knowledgebase{},
	); err != nil {
		t.Fatal(err)
	}

	joined := entity.TenantMembershipStatusJoined
	rootID := "dept-root"
	subID := "dept-sub"
	leafID := "dept-leaf"
	expired := time.Now().Add(-time.Hour).UnixMilli()
	future := time.Now().Add(time.Hour).UnixMilli()

	for _, row := range []interface{}{
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.UserTenant{ID: "ut-owner", TenantID: "team", UserID: "owner", Role: string(RoleOwner), Status: &joined},
		&entity.UserTenant{ID: "ut-admin", TenantID: "team", UserID: "admin", Role: string(RoleAdmin), Status: &joined},
		&entity.UserTenant{ID: "ut-ed", TenantID: "team", UserID: "editor", Role: string(RoleNormal), Status: &joined},
		&entity.UserTenant{ID: "ut-other", TenantID: "team", UserID: "other", Role: string(RoleNormal), Status: &joined},
		&entity.WorkspaceDepartment{ID: rootID, TenantID: "team", Name: "Corp", NameKey: "corp", Path: "/" + rootID + "/", Depth: 1},
		&entity.WorkspaceDepartment{ID: subID, TenantID: "team", Name: "R&D", NameKey: "r&d", ParentID: &rootID, Path: "/" + rootID + "/" + subID + "/", Depth: 2},
		&entity.WorkspaceDepartment{ID: leafID, TenantID: "team", Name: "Platform", NameKey: "platform", ParentID: &subID, Path: "/" + rootID + "/" + subID + "/" + leafID + "/", Depth: 3},
		&entity.WorkspaceDepartmentMember{ID: "dm-1", TenantID: "team", DepartmentID: leafID, UserID: "editor", IsPrimary: true},
		&entity.Knowledgebase{ID: "kb-rd", TenantID: "team", Name: "R&D Docs", CreatedBy: "owner", Permission: "team", Status: &joined},
		&entity.Knowledgebase{ID: "kb-private", TenantID: "team", Name: "Editor Private", CreatedBy: "editor", Permission: "me", Status: &joined},
		&entity.Knowledgebase{ID: "kb-expired", TenantID: "team", Name: "Expired Share", CreatedBy: "owner", Permission: "me", Status: &joined},
		&entity.ResourceGrant{ID: "g-1", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-rd", SubjectType: entity.GrantSubjectUser, SubjectID: "owner", PermissionMask: ResourcePermissionOwner, GrantedBy: "owner"},
		&entity.ResourceGrant{ID: "g-2", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-rd", SubjectType: entity.GrantSubjectDepartment, SubjectID: subID, PermissionMask: ResourcePermissionRead, GrantedBy: "owner", ExpiresAt: &future},
		&entity.ResourceGrant{ID: "g-3", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-private", SubjectType: entity.GrantSubjectUser, SubjectID: "editor", PermissionMask: ResourcePermissionOwner, GrantedBy: "editor"},
		&entity.ResourceGrant{ID: "g-4", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-expired", SubjectType: entity.GrantSubjectUser, SubjectID: "owner", PermissionMask: ResourcePermissionOwner, GrantedBy: "owner"},
		&entity.ResourceGrant{ID: "g-5", TenantID: "team", ResourceKind: "dataset", ResourceID: "kb-expired", SubjectType: entity.GrantSubjectUser, SubjectID: "other", PermissionMask: ResourcePermissionRead, GrantedBy: "owner", ExpiresAt: &expired},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	checker := NewDatabaseChecker(db)
	editorCtx := WithWorkspaceTeam(WithIdentity(t.Context(), "editor", "team"), "team")
	otherCtx := WithWorkspaceTeam(WithIdentity(t.Context(), "other", "team"), "team")
	adminCtx := WithWorkspaceTeam(WithIdentity(t.Context(), "admin", "team"), "team")

	kbRD := ResourceRef{Kind: ResourceKindDataset, ID: "kb-rd"}
	kbPrivate := ResourceRef{Kind: ResourceKindDataset, ID: "kb-private"}
	kbExpired := ResourceRef{Kind: ResourceKindDataset, ID: "kb-expired"}

	// Editor inherits Read from ancestor department R&D, but cannot Update/Delete.
	if err := checker.CheckResource(editorCtx, kbRD, OperationRead); err != nil {
		t.Fatalf("editor should inherit read via ancestor department: %v", err)
	}
	if err := checker.CheckResource(editorCtx, kbRD, OperationUpdate); err == nil {
		t.Fatal("editor with read-only department grant should not update dataset")
	}
	if err := checker.CheckResource(editorCtx, kbRD, OperationDelete); err == nil {
		t.Fatal("editor should not delete another user's dataset")
	}

	// Other user (not in R&D) cannot read kb-rd, and expired grant is rejected.
	if err := checker.CheckResource(otherCtx, kbRD, OperationRead); err == nil {
		t.Fatal("non-department member read R&D dataset")
	}
	if err := checker.CheckResource(otherCtx, kbExpired, OperationRead); err == nil {
		t.Fatal("expired grant still allowed read")
	}

	// Admin cannot view another user's private dataset.
	if err := checker.CheckResource(adminCtx, kbPrivate, OperationRead); err == nil {
		t.Fatal("admin bypassed another member's private dataset")
	}
	// Admin can still manage team-shared kb-rd.
	if err := checker.CheckResource(adminCtx, kbRD, OperationDelete); err != nil {
		t.Fatalf("admin should manage team dataset: %v", err)
	}

	// Verify SQL QueryScope pushdown matches exact accessible datasets.
	qs, err := checker.QueryScope(editorCtx, ScopeQuery{TenantID: "team", Kind: ResourceKindDataset, Operation: OperationRead})
	if err != nil {
		t.Fatal(err)
	}
	var editorKBs []string
	if err := qs.Apply(db.Model(&entity.Knowledgebase{})).Order("id").Pluck("id", &editorKBs).Error; err != nil {
		t.Fatal(err)
	}
	if len(editorKBs) != 2 || editorKBs[0] != "kb-private" || editorKBs[1] != "kb-rd" {
		t.Fatalf("unexpected QueryScope datasets for editor: %v", editorKBs)
	}

	// Admin QueryScope must NOT include editor's private dataset.
	adminQS, err := checker.QueryScope(adminCtx, ScopeQuery{TenantID: "team", Kind: ResourceKindDataset, Operation: OperationRead})
	if err != nil {
		t.Fatal(err)
	}
	var adminKBs []string
	if err := adminQS.Apply(db.Model(&entity.Knowledgebase{})).Order("id").Pluck("id", &adminKBs).Error; err != nil {
		t.Fatal(err)
	}
	if len(adminKBs) != 1 || adminKBs[0] != "kb-rd" {
		t.Fatalf("unexpected QueryScope datasets for admin: %v", adminKBs)
	}
}

func TestResolveAccessesBatchPreloadAvoidsNPlusOneAndHasTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&entity.Tenant{},
		&entity.UserTenant{},
		&entity.WorkspaceDepartment{},
		&entity.WorkspaceDepartmentMember{},
		&entity.ResourceGrant{},
		&entity.Knowledgebase{},
	); err != nil {
		t.Fatal(err)
	}

	joined := entity.TenantMembershipStatusJoined
	if err := db.Create(&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.UserTenant{ID: "ut-owner", TenantID: "team", UserID: "owner", Role: string(RoleOwner), Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.UserTenant{ID: "ut-ed", TenantID: "team", UserID: "editor", Role: string(RoleNormal), Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}

	const totalDatasets = 40
	refs := make([]ResourceRef, 0, totalDatasets)
	for i := 0; i < totalDatasets; i++ {
		kbID := fmt.Sprintf("kb-%02d", i)
		if err := db.Create(&entity.Knowledgebase{ID: kbID, TenantID: "team", Name: kbID, CreatedBy: "owner", Permission: "team", Status: &joined}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&entity.ResourceGrant{
			ID: fmt.Sprintf("g-own-%02d", i), TenantID: "team", ResourceKind: "dataset", ResourceID: kbID,
			SubjectType: entity.GrantSubjectUser, SubjectID: "owner", PermissionMask: ResourcePermissionOwner, GrantedBy: "owner",
		}).Error; err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			if err := db.Create(&entity.ResourceGrant{
				ID: fmt.Sprintf("g-ed-%02d", i), TenantID: "team", ResourceKind: "dataset", ResourceID: kbID,
				SubjectType: entity.GrantSubjectUser, SubjectID: "editor", PermissionMask: ResourcePermissionRead, GrantedBy: "owner",
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
		refs = append(refs, ResourceRef{Kind: ResourceKindDataset, ID: kbID})
	}

	checker := NewDatabaseChecker(db)
	editorCtx := WithWorkspaceTeam(WithIdentity(t.Context(), "editor", "team"), "team")

	// Warm up table existence cache once.
	if _, err := checker.ResolveAccesses(editorCtx, refs[:1]); err != nil {
		t.Fatal(err)
	}

	var totalSQL, metadataSQL int
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_queries", func(tx *gorm.DB) {
		totalSQL++
		sql := strings.ToLower(tx.Statement.SQL.String())
		if strings.Contains(sql, "sqlite_master") || strings.Contains(sql, "information_schema") {
			metadataSQL++
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Callback().Query().Remove("test:count_queries") }()

	accesses, err := checker.ResolveAccesses(editorCtx, refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(accesses) != totalDatasets/2 {
		t.Fatalf("expected %d accessible datasets, got %d", totalDatasets/2, len(accesses))
	}
	if metadataSQL != 0 {
		t.Fatalf("expected 0 metadata/HasTable queries on hot path, got %d", metadataSQL)
	}
	// Constant number of SQL queries (datasets + owners + workspaces + grants + membership + depts),
	// far below O(N) for 40 resources.
	if totalSQL > 12 {
		t.Fatalf("expected constant batched SQL queries (<=12) for %d datasets, got %d", totalDatasets, totalSQL)
	}
}
