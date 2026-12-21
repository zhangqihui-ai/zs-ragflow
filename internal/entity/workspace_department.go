//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package entity

const (
	DepartmentKindDepartment    = "department"
	DepartmentKindProject       = "project"
	MaxWorkspaceDepartmentDepth = 8
)

// WorkspaceDepartment organizes members into a nested department or project group tree inside one team workspace.
type WorkspaceDepartment struct {
	ID          string  `gorm:"column:id;primaryKey;size:32" json:"id"`
	TenantID    string  `gorm:"column:tenant_id;size:32;not null;uniqueIndex:idx_workspace_department_name,priority:1;index:idx_ws_dept_tenant_path,priority:1" json:"-"`
	Name        string  `gorm:"column:name;size:128;not null" json:"name"`
	ParentID    *string `gorm:"column:parent_id;size:32;index" json:"parent_id"`
	Kind        string  `gorm:"column:kind;size:16;not null;default:'department';index" json:"kind"`
	Path        string  `gorm:"column:path;size:512;not null;default:'';index:idx_ws_dept_tenant_path,priority:2" json:"path"`
	Depth       int     `gorm:"column:depth;not null;default:1" json:"depth"`
	Description string  `gorm:"size:512;not null;default:''" json:"description"`
	NameKey     string  `gorm:"column:name_key;size:128;not null;uniqueIndex:idx_workspace_department_name,priority:2" json:"-"`
	BaseModel
}

func (WorkspaceDepartment) TableName() string {
	return "workspace_department"
}

// WorkspaceDepartmentMember links one workspace member to one or more departments/project groups.
type WorkspaceDepartmentMember struct {
	ID           string `gorm:"column:id;primaryKey;size:32" json:"id"`
	TenantID     string `gorm:"column:tenant_id;size:32;not null;uniqueIndex:idx_ws_dept_member,priority:1;index:idx_ws_dept_member_user,priority:1" json:"tenant_id"`
	DepartmentID string `gorm:"column:department_id;size:32;not null;uniqueIndex:idx_ws_dept_member,priority:2;index" json:"department_id"`
	UserID       string `gorm:"column:user_id;size:32;not null;uniqueIndex:idx_ws_dept_member,priority:3;index:idx_ws_dept_member_user,priority:2" json:"user_id"`
	IsPrimary    bool   `gorm:"column:is_primary;not null;default:false" json:"is_primary"`
	BaseModel
}

func (WorkspaceDepartmentMember) TableName() string {
	return "workspace_department_member"
}
