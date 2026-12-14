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

// WorkspaceDepartment organizes members inside one team workspace.
type WorkspaceDepartment struct {
	ID          string  `gorm:"column:id;primaryKey;size:32" json:"id"`
	TenantID    string  `gorm:"column:tenant_id;size:32;not null;uniqueIndex:idx_workspace_department_name,priority:1" json:"-"`
	Name        string  `gorm:"column:name;size:128;not null" json:"name"`
	ParentID    *string `gorm:"column:parent_id;size:32;index" json:"parent_id"`
	Description string  `gorm:"size:512;not null;default:''" json:"description"`
	NameKey     string  `gorm:"column:name_key;size:128;not null;uniqueIndex:idx_workspace_department_name,priority:2" json:"-"`
	BaseModel
}

func (WorkspaceDepartment) TableName() string {
	return "workspace_department"
}
