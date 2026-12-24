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

package service

import (
	"context"
	"errors"
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestBuiltinCompilationDefaults(t *testing.T) {
	db := setupCompilationGroupTestDB(t)
	if err := db.AutoMigrate(&entity.BuiltinCompilationDefault{}, &entity.UserTenant{}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("../..")
	active := string(entity.StatusValid)
	for _, member := range []entity.UserTenant{
		{ID: "owner", TenantID: "tenant-a", UserID: "owner-a", Role: string(permission.RoleOwner), Status: &active},
		{ID: "member", TenantID: "tenant-a", UserID: "member-a", Role: string(permission.RoleNormal), Status: &active},
		{ID: "other", TenantID: "tenant-b", UserID: "owner-b", Role: string(permission.RoleOwner), Status: &active},
	} {
		if err := db.Create(&member).Error; err != nil {
			t.Fatal(err)
		}
	}
	owner := permission.WithIdentity(t.Context(), "owner-a", "tenant-a")
	member := permission.WithIdentity(t.Context(), "member-a", "tenant-a")
	other := permission.WithIdentity(t.Context(), "owner-b", "tenant-b")
	svc := NewCompilationTemplateService()
	factory, err := svc.ListBuiltinDefaults(owner)
	if err != nil || !factory.Editable || len(factory.Templates) != 6 {
		t.Fatalf("factory catalog = %+v, err = %v", factory, err)
	}
	factoryByID := make(map[string]*BuiltinTemplate)
	for _, template := range factory.Templates {
		factoryByID[template.ID] = template
		if err := svc.SaveBuiltinDefault(owner, template.ID, BuiltinCompilationDefaultRequest{
			Description: template.Description, Config: template.Config,
		}); err != nil {
			t.Fatalf("save factory defaults for %s: %v", template.ID, err)
		}
	}
	graph := factoryByID["knowledge_graph"]
	request := BuiltinCompilationDefaultRequest{
		Description: "Tenant-specific graph",
		Config: entity.JSONMap{
			"global_rules": "Test rules",
			"kind":         "wiki",
			"llm_id":       "untrusted",
		},
	}
	if err := svc.SaveBuiltinDefault(member, graph.ID, request); !errors.Is(err, permission.ErrMembershipNotFound) {
		t.Fatalf("member save error = %v", err)
	}
	if err := svc.SaveBuiltinDefault(owner, "session_graph", request); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("save hidden template error = %v", err)
	}
	if err := svc.SaveBuiltinDefault(owner, graph.ID, request); err != nil {
		t.Fatal(err)
	}

	readTemplate := func(ctx context.Context, id string, editable bool) *BuiltinTemplate {
		t.Helper()
		catalog, err := svc.ListBuiltinDefaults(ctx)
		if err != nil || catalog.Editable != editable {
			t.Fatalf("catalog = %+v, err = %v", catalog, err)
		}
		for _, template := range catalog.Templates {
			if template.ID == id {
				return template
			}
		}
		t.Fatalf("%s is missing from catalog", id)
		return nil
	}
	saved := readTemplate(member, graph.ID, false)
	if saved.DisplayName != graph.DisplayName || saved.Kind != graph.Kind ||
		saved.Config["kind"] != graph.Kind || saved.Config["llm_id"] == "untrusted" ||
		saved.Description != request.Description || saved.Config["global_rules"] != "Test rules" ||
		saved.Config["entity"] == nil {
		t.Errorf("unexpected saved default: %+v", saved)
	}
	if isolated := readTemplate(other, graph.ID, true); isolated.Description != graph.Description {
		t.Errorf("another tenant reads updated description: %q", isolated.Description)
	}
	pageIndex := factoryByID["page_index"]
	section := pageIndex.Config["entity"].(map[string]interface{})
	if err := svc.SaveBuiltinDefault(owner, pageIndex.ID, BuiltinCompilationDefaultRequest{
		Description: pageIndex.Description,
		Config: entity.JSONMap{"entity": map[string]interface{}{
			"description": "Edited section", "fields": section["fields"],
		}},
	}); err != nil {
		t.Fatal(err)
	}
	savedSection := readTemplate(owner, pageIndex.ID, true).Config["entity"].(map[string]interface{})
	if savedSection["description"] != "Edited section" || savedSection["output_fields"] == nil {
		t.Errorf("PageIndex save lost editable fields or built-in output configuration: %+v", savedSection)
	}
	if err := svc.ResetBuiltinDefault(member, graph.ID); !errors.Is(err, permission.ErrMembershipNotFound) {
		t.Fatalf("member reset error = %v", err)
	}
	if err := svc.ResetBuiltinDefault(owner, graph.ID); err != nil {
		t.Fatal(err)
	}
	if restored := readTemplate(member, graph.ID, false); restored.Description != graph.Description ||
		restored.Config["global_rules"] != graph.Config["global_rules"] {
		t.Errorf("restored default differs from system preset: %+v", restored)
	}
}

func TestBuiltinCompilerPipelineDefaults(t *testing.T) {
	db := setupCompilationGroupTestDB(t)
	if err := db.AutoMigrate(&entity.BuiltinCompilationDefault{}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("../..")
	if err := db.Create(&entity.BuiltinCompilationDefault{TenantID: "a", TemplateID: "wiki", Config: entity.JSONMap{"instruction": "tenant a"}}).Error; err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"wiki", "tree", "timeline", "page_index", "knowledge_graph", "mind_map"} {
		template, err := ResolveBuiltinCompiler(t.Context(), db, "b", kind)
		if err != nil || template.Kind != kind || template.Config["instruction"] == "tenant a" {
			t.Fatalf("%s: %v %v", kind, template, err)
		}
	}
	template, err := ResolveBuiltinCompiler(t.Context(), db, "a", "wiki")
	if err != nil || template.Config["instruction"] != "tenant a" {
		t.Fatalf("override: %v %v", template, err)
	}
}
