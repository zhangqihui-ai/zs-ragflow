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
	GrantSubjectUser       = "user"
	GrantSubjectDepartment = "department"
	GrantSubjectTenant     = "tenant"

	DatasetACLModeDataset  = "dataset"
	DatasetACLModeDocument = "document"
)

// FeatureActionMask bits for tenant role feature permissions.
const (
	FeatureActionEnable int32 = 1 << iota
	FeatureActionRead
	FeatureActionWrite
	FeatureActionShare
)

// TenantRole defines a built-in or tenant-custom role within a workspace.
type TenantRole struct {
	ID          string `gorm:"column:id;primaryKey;size:32" json:"id"`
	TenantID    string `gorm:"column:tenant_id;size:32;not null;uniqueIndex:idx_tenant_role_name,priority:1" json:"tenant_id"`
	Name        string `gorm:"column:name;size:64;not null" json:"name"`
	NameKey     string `gorm:"column:name_key;size:64;not null;uniqueIndex:idx_tenant_role_name,priority:2" json:"-"`
	BaseRole    string `gorm:"column:base_role;size:16;not null;default:'normal'" json:"base_role"`
	IsBuiltin   bool   `gorm:"column:is_builtin;not null;default:false" json:"is_builtin"`
	IsDefault   bool   `gorm:"column:is_default;not null;default:false" json:"is_default"`
	Description string `gorm:"column:description;size:256;not null;default:''" json:"description"`
	BaseModel
}

func (TenantRole) TableName() string {
	return "tenant_role"
}

// TenantRolePermission stores feature-level capability masks for a tenant role.
type TenantRolePermission struct {
	ID         string `gorm:"column:id;primaryKey;size:32" json:"id"`
	TenantID   string `gorm:"column:tenant_id;size:32;not null;index" json:"tenant_id"`
	RoleID     string `gorm:"column:role_id;size:32;not null;uniqueIndex:idx_tenant_role_feature,priority:1" json:"role_id"`
	Feature    string `gorm:"column:feature;size:64;not null;uniqueIndex:idx_tenant_role_feature,priority:2" json:"feature"`
	ActionMask int32  `gorm:"column:action_mask;not null;default:0" json:"action_mask"`
	BaseModel
}

func (TenantRolePermission) TableName() string {
	return "tenant_role_permission"
}

// ResourceGrant stores explicit resource-level ACL grants separated from content indexes.
type ResourceGrant struct {
	ID             string `gorm:"column:id;primaryKey;size:32" json:"id"`
	TenantID       string `gorm:"column:tenant_id;size:32;not null;index:idx_grant_lookup,priority:1;index:idx_grant_subject,priority:1" json:"tenant_id"`
	ResourceKind   string `gorm:"column:resource_kind;size:32;not null;uniqueIndex:idx_grant_uniq,priority:1;index:idx_grant_lookup,priority:2;index:idx_grant_subject,priority:4" json:"resource_kind"`
	ResourceID     string `gorm:"column:resource_id;size:32;not null;uniqueIndex:idx_grant_uniq,priority:2;index:idx_grant_lookup,priority:3" json:"resource_id"`
	SubjectType    string `gorm:"column:subject_type;size:16;not null;uniqueIndex:idx_grant_uniq,priority:3;index:idx_grant_subject,priority:2" json:"subject_type"`
	SubjectID      string `gorm:"column:subject_id;size:32;not null;uniqueIndex:idx_grant_uniq,priority:4;index:idx_grant_subject,priority:3" json:"subject_id"`
	PermissionMask int32  `gorm:"column:permission_mask;not null" json:"permission_mask"`
	GrantedBy      string `gorm:"column:granted_by;size:32;not null" json:"granted_by"`
	ExpiresAt      *int64 `gorm:"column:expires_at;index" json:"expires_at,omitempty"`
	BaseModel
}

func (ResourceGrant) TableName() string {
	return "resource_grant"
}
