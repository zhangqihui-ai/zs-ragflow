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

// BuiltinCompilationDefault stores a tenant's overrides for a built-in template.
type BuiltinCompilationDefault struct {
	TenantID    string  `gorm:"size:32;primaryKey"`
	TemplateID  string  `gorm:"size:64;primaryKey"`
	Description string  `gorm:"size:1024;not null"`
	Config      JSONMap `gorm:"not null"`
}

func (BuiltinCompilationDefault) TableName() string {
	return "builtin_compilation_default"
}
