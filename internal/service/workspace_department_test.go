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
	if err := db.AutoMigrate(&entity.WorkspaceDepartment{}); err != nil {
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
	department, err := svc.SaveWorkspaceDepartment(owner, "team", "", " Engineering ")
	if err != nil || department.Name != "Engineering" {
		t.Fatalf("create department: %+v, %v", department, err)
	}
	foreign, err := svc.SaveWorkspaceDepartment(other, "other", "", "Engineering")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveWorkspaceDepartment(owner, "team", "", "engineering"); err == nil {
		t.Fatal("accepted duplicate department")
	}
	if _, err := svc.SaveWorkspaceDepartment(member, "team", "", "Operations"); err == nil {
		t.Fatal("ordinary member created a department")
	}
	if _, err := svc.ListWorkspaceDepartments(invitee, "team"); err == nil {
		t.Fatal("invitee listed departments")
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &foreign.ID, []string{"member"}); err == nil {
		t.Fatal("assigned a department from another workspace")
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &department.ID, []string{"member", "invitee"}); err == nil {
		t.Fatal("accepted a batch containing a pending invitation")
	}
	rows, total, err := svc.ListWorkspaceMembers(member, "team", "", "unassigned", 1, 1)
	if err != nil || total != 2 || len(rows) != 1 {
		t.Fatalf("unassigned members page = %+v, %d, %v", rows, total, err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", &department.ID, []string{"owner", "member"}); err != nil {
		t.Fatal(err)
	}
	if err := permission.NewDatabaseChecker(db).CheckResource(member, pipeline, permission.OperationUpdate); err != nil {
		t.Fatalf("department assignment changed access to the shared pipeline: %v", err)
	}
	departments, err := svc.ListWorkspaceDepartments(member, "team")
	if err != nil || departments.MemberCount != 2 || len(departments.Departments) != 1 || departments.Departments[0].MemberCount != 2 {
		t.Fatalf("department counts = %+v, %v", departments, err)
	}
	rows, total, err = svc.ListWorkspaceMembers(member, "team", "member@", department.ID, 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].UserID != "member" || rows[0].DepartmentID == nil || *rows[0].DepartmentID != department.ID || rows[0].Role != "normal" {
		t.Fatalf("filtered members = %+v, %d, %v", rows, total, err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", department.ID); err == nil {
		t.Fatal("deleted a populated department")
	}
	if teamDepartment, err := svc.SaveWorkspaceDepartment(owner, "team", department.ID, "Platform"); err != nil || teamDepartment.Name != "Platform" {
		t.Fatalf("rename department: %+v, %v", teamDepartment, err)
	}
	if code, err := svc.RemoveMember(owner, "team", "member"); err != nil || code != common.CodeSuccess {
		t.Fatalf("remove member: %v, %v", code, err)
	}
	var membership entity.UserTenant
	if err := db.Where("id = ?", "member-team").Take(&membership).Error; err != nil || membership.WorkspaceDepartmentID != nil {
		t.Fatalf("removed membership retained its department: %+v, %v", membership, err)
	}
	if _, code, err := svc.AddMember(owner, "team", &AddMemberRequest{Email: "member@example.test"}); err != nil || code != common.CodeSuccess {
		t.Fatalf("invite former member: %v, %v", code, err)
	}
	if code, err := svc.AcceptInvite(member, "team"); err != nil || code != common.CodeSuccess {
		t.Fatalf("former member rejoins: %v, %v", code, err)
	}
	rows, total, err = svc.ListWorkspaceMembers(owner, "team", "member@", "unassigned", 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].DepartmentID != nil {
		t.Fatalf("rejoined member should be unassigned: %+v, %d, %v", rows, total, err)
	}
	if err := svc.AssignWorkspaceDepartment(owner, "team", nil, []string{"owner"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWorkspaceDepartment(owner, "team", department.ID); err != nil {
		t.Fatal(err)
	}
}
