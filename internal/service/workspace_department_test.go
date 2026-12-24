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

package service

import (
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestWorkspaceDepartmentMembershipLifecycle(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	if err := db.AutoMigrate(&entity.WorkspaceDepartment{}, &entity.WorkspaceDepartmentMember{}); err != nil {
		t.Fatal(err)
	}
	joined, invited := entity.TenantMembershipStatusJoined, entity.TenantMembershipStatusInvited
	for _, row := range []interface{}{
		&entity.User{ID: "owner", Nickname: "Owner", Email: "owner@example.test", IsActive: "1"},
		&entity.User{ID: "member", Nickname: "Member", Email: "member@example.test", IsActive: "1"},
		&entity.User{ID: "invitee", Nickname: "Invitee", Email: "invitee@example.test", IsActive: "1"},
		&entity.Tenant{ID: "team", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.Tenant{ID: "other", WorkspaceType: entity.WorkspaceEnterprise, Status: &joined},
		&entity.UserTenant{ID: "owner-team", UserID: "owner", TenantID: "team", Role: "owner", Status: &joined},
		&entity.UserTenant{ID: "owner-other", UserID: "owner", TenantID: "other", Role: "owner", Status: &joined},
		&entity.UserTenant{ID: "member-team", UserID: "member", TenantID: "team", Role: "normal", Status: &joined},
		&entity.UserTenant{ID: "invitee-team", UserID: "invitee", TenantID: "team", Status: &invited},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	teamID := "team"
	if err := db.Create(&entity.UserCanvas{
		ID: "shared-pipeline", UserID: "owner", TenantID: &teamID, CanvasCategory: "dataflow_canvas",
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewTenantService()
	owner := permission.WithIdentity(t.Context(), "owner", "team")
	member := permission.WithIdentity(t.Context(), "member", "team")
	invitee := permission.WithIdentity(t.Context(), "invitee", "team")
	other := permission.WithIdentity(t.Context(), "owner", "other")
	pipeline := permission.ResourceRef{Kind: permission.ResourceKindCanvas, ID: "shared-pipeline"}
	if err := permission.NewDatabaseChecker(db).CheckResource(member, pipeline, permission.OperationUpdate); err != nil {
		t.Fatalf("member cannot edit shared pipeline before assignment: %v", err)
	}
	department, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: " Engineering "})
	if err != nil || department.Name != "Engineering" {
		t.Fatalf("create department: %+v, %v", department, err)
	}
	foreign, err := svc.SaveWorkspaceDepartment(other, "other", "", DepartmentInput{Name: "Engineering"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: "engineering"}); err == nil {
		t.Fatal("accepted duplicate department")
	}
	if _, err := svc.SaveWorkspaceDepartment(member, "team", "", DepartmentInput{Name: "Operations"}); err == nil {
		t.Fatal("ordinary member created a department")
	}
	if _, err := svc.ListWorkspaceDepartments(invitee, "team"); err == nil {
		t.Fatal("invitee listed departments")
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &foreign.ID, []string{"member"}, nil); err == nil {
		t.Fatal("assigned a department from another workspace")
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &department.ID, []string{"member", "invitee"}, nil); err == nil {
		t.Fatal("accepted a batch containing a pending invitation")
	}
	rows, total, err := svc.ListWorkspaceMembers(member, "team", WorkspaceMemberFilter{Keywords: "", DepartmentID: "unassigned", Status: joined}, 1, 1)
	if err != nil || total != 2 || len(rows) != 1 {
		t.Fatalf("unassigned members page = %+v, %d, %v", rows, total, err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &department.ID, []string{"owner", "member"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(member, pipeline, permission.OperationUpdate); err != nil {
		t.Fatalf("department assignment changed access to the shared pipeline: %v", err)
	}
	departments, err := svc.ListWorkspaceDepartments(member, "team")
	if err != nil || departments.MemberCount != 2 || len(departments.Departments) != 1 || departments.Departments[0].MemberCount != 2 {
		t.Fatalf("department counts = %+v, %v", departments, err)
	}
	rows, total, err = svc.ListWorkspaceMembers(member, "team", WorkspaceMemberFilter{Keywords: "member@", DepartmentID: department.ID}, 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].UserID != "member" || rows[0].DepartmentID == nil || *rows[0].DepartmentID != department.ID || rows[0].Role != "normal" {
		t.Fatalf("filtered members = %+v, %d, %v", rows, total, err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", department.ID); err == nil {
		t.Fatal("deleted a populated department")
	}
	if teamDepartment, err := svc.SaveWorkspaceDepartment(owner, "team", department.ID, DepartmentInput{Name: "Platform"}); err != nil || teamDepartment.Name != "Platform" {
		t.Fatalf("rename department: %+v, %v", teamDepartment, err)
	}
	child, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: "Child", ParentID: &department.ID})
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: "Grandchild", ParentID: &child.ID})
	if err != nil || grandchild.Depth != 3 || grandchild.Path != "/"+department.ID+"/"+child.ID+"/"+grandchild.ID+"/" {
		t.Fatalf("expected 3rd level department, got %+v, err=%v", grandchild, err)
	}
	// Moving an ancestor under its own descendant must be rejected.
	if _, err := svc.SaveWorkspaceDepartment(owner, "team", department.ID, DepartmentInput{Name: "Platform", ParentID: &grandchild.ID}); err == nil {
		t.Fatal("allowed cyclic department move")
	}
	projectKind := "project"
	if _, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: "Unsupported", Kind: &projectKind}); err == nil {
		t.Fatal("project creation allowed")
	}
	if _, err := svc.SaveWorkspaceDepartment(owner, "team", child.ID, DepartmentInput{Name: child.Name, Kind: &projectKind}); err == nil {
		t.Fatal("department changed to project")
	}
	otherDepartment, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: "Research"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveWorkspaceDepartment(owner, "team", "", DepartmentInput{Name: "Foreign", ParentID: &foreign.ID}); err == nil {
		t.Fatal("allowed foreign parent")
	}
	batch := []string{"member", "owner"}
	if err := svc.SetMemberDepartments(member, "team", batch, []string{otherDepartment.ID}); err == nil {
		t.Fatal("ordinary member changed departments")
	}
	if err := svc.SetMemberDepartments(owner, "team", batch, []string{otherDepartment.ID, department.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetMemberDepartments(owner, "team", batch, []string{foreign.ID}); err == nil {
		t.Fatal("accepted foreign department")
	}
	for _, actor := range []string{"owner", "member"} {
		var links []entity.WorkspaceDepartmentMember
		if err := db.Where("tenant_id=? AND user_id=?", "team", actor).Order("is_primary desc").Find(&links).Error; err != nil || len(links) != 2 || !links[0].IsPrimary || links[0].DepartmentID != otherDepartment.ID || links[1].IsPrimary || links[1].DepartmentID != department.ID {
			t.Fatalf("department links: %+v %v", links, err)
		}
	}
	if got, err := svc.ListWorkspaceDepartments(member, "team"); err != nil || got.PrimaryDepartmentID != otherDepartment.ID {
		t.Fatalf("primary: %+v %v", got, err)
	}
	if err := svc.SetMemberDepartments(owner, "team", batch, []string{department.ID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &grandchild.ID, []string{"member"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &otherDepartment.ID, []string{"member"}, nil); err != nil {
		t.Fatal(err)
	}
	departments, err = svc.ListWorkspaceDepartments(member, "team")
	if err != nil || departments.PrimaryDepartmentID != department.ID {
		t.Fatalf("primary department: %+v, %v", departments, err)
	}
	// Member belongs to department (direct), grandchild (depth 3), and otherDepartment (depth 1):
	// department ancestor filter must still find member once without double counting.
	rows, total, err = svc.ListWorkspaceMembers(owner, "team", WorkspaceMemberFilter{DepartmentID: department.ID, Role: "normal", Status: joined}, 1, 20)
	if err != nil || total != 1 || rows[0].UserID != "member" || len(rows[0].DepartmentIDs) < 2 {
		t.Fatalf("parent filter with multi-dept: total=%d rows=%+v err=%v", total, rows, err)
	}
	// Clean up extra departments before continuing existing lifecycle checks.
	if err := svc.AssignWorkspaceDepartment(owner, "team", &grandchild.ID, nil, []string{"member"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &otherDepartment.ID, nil, []string{"member"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", grandchild.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", otherDepartment.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &child.ID, []string{"member"}, nil); err != nil {
		t.Fatal(err)
	}
	rows, total, err = svc.ListWorkspaceMembers(owner, "team", WorkspaceMemberFilter{DepartmentID: department.ID, Role: "normal", Status: joined}, 1, 20)
	if err != nil || total != 1 || rows[0].UserID != "member" {
		t.Fatalf("parent filter: %v %v", total, err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &child.ID, []string{"owner"}, []string{"member"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", department.ID); err == nil {
		t.Fatal("deleted parent")
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &department.ID, []string{"owner"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.Knowledgebase{ID: "private", TenantID: "team", CreatedBy: "member", Permission: "me", Status: &joined}).Error; err != nil {
		t.Fatal(err)
	}
	if code, err := svc.RemoveMember(owner, "team", "member", ""); err == nil || code != common.CodeConflict {
		t.Fatal("removed private dataset owner")
	}
	if err := db.Where("id = ?", "private").Delete(&entity.Knowledgebase{}).Error; err != nil {
		t.Fatal(err)
	}
	if code, err := svc.RemoveMember(owner, "team", "member", ""); err != nil || code != common.CodeSuccess {
		t.Fatalf("remove member: %v, %v", code, err)
	}
	var membership entity.UserTenant
	if err := db.Where("id = ?", "member-team").Take(&membership).Error; err != nil || membership.WorkspaceDepartmentID != nil {
		t.Fatalf("removed membership retained its department: %+v, %v", membership, err)
	}
	if _, code, err := svc.AddMember(owner, "team", &AddMemberRequest{Email: "member@example.test", Role: TenantRoleViewer, DepartmentID: &child.ID}); err != nil || code != common.CodeSuccess {
		t.Fatalf("invite former member: %v, %v", code, err)
	}
	rows, total, err = svc.ListWorkspaceMembers(owner, "team", WorkspaceMemberFilter{Keywords: "member@", DepartmentID: child.ID}, 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].Role != TenantRoleViewer || rows[0].JoinedAt == nil || rows[0].DepartmentID == nil || *rows[0].DepartmentID != child.ID {
		t.Fatalf("rejoined member should have invited department: %+v, %d, %v", rows, total, err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(member, pipeline, permission.OperationUpdate); err == nil {
		t.Fatal("viewer edited pipeline")
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(member, pipeline, permission.OperationRead); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetWorkspaceMemberRole(member, "team", "member", "admin"); err == nil {
		t.Fatal("viewer self promoted")
	}
	if err := svc.SetWorkspaceMemberRole(owner, "team", "member", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetWorkspaceMemberRole(member, "team", "member", "viewer"); err == nil {
		t.Fatal("admin changed administrator role")
	}
	if _, _, err := svc.AddMember(member, "team", &AddMemberRequest{Email: "invitee@example.test", Role: "admin"}); err == nil {
		t.Fatal("admin invited administrator")
	}
	if err := svc.SetWorkspaceMemberRole(owner, "team", "member", "editor"); err != nil {
		t.Fatal(err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(member, pipeline, permission.OperationUpdate); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &child.ID, nil, []string{"owner"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", nil, []string{"member"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", child.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", nil, []string{"owner"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", department.ID); err != nil {
		t.Fatal(err)
	}
}
