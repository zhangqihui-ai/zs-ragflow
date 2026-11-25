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
	"errors"
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestCreatePipelineBuiltinGroup(t *testing.T) {
	db := setupCompilationGroupTestDB(t)
	if err := db.AutoMigrate(&entity.BuiltinCompilationDefault{}, &entity.UserTenant{}, &entity.UserCanvas{}); err != nil {
		t.Fatal(err)
	}
	t.Chdir("../..")
	const owner = "tenant-a"
	ctx := permission.WithIdentity(t.Context(), owner, owner)
	active := string(entity.StatusValid)
	if err := db.Create(&entity.UserTenant{
		ID: "membership", TenantID: owner, UserID: owner, Role: string(permission.RoleOwner), Status: &active,
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []*entity.UserCanvas{
		{ID: "pipeline-a", UserID: owner, Title: strptr("图谱管道"), CanvasCategory: "dataflow_canvas"},
		{ID: "pipeline-b", UserID: owner, Title: strptr("另一条管道"), CanvasCategory: "dataflow_canvas"},
		{ID: "workflow", UserID: owner, Title: strptr("工作流"), CanvasCategory: "agent_canvas"},
		{ID: "other-tenant", UserID: "tenant-b", Title: strptr("Other"), CanvasCategory: "dataflow_canvas"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	defaults := NewCompilationTemplateService()
	if err := defaults.SaveBuiltinDefault(ctx, "knowledge_graph", BuiltinCompilationDefaultRequest{
		Description: "Configured default",
		Config:      entity.JSONMap{"global_rules": "Tenant-specific rules"},
	}); err != nil {
		t.Fatal(err)
	}

	svc := NewCompilationTemplateGroupService()
	manual := seedCompilationGroup(t, svc, owner, "手动算子", "手动算子")
	if manual.AutoCreated {
		t.Fatal("manual group was marked automatic")
	}
	graph, err := svc.CreatePipelineBuiltinGroup(ctx, "pipeline-a", "knowledge_graph")
	if err != nil || graph.Name != "图谱管道创建的" || !graph.AutoCreated || len(graph.Templates) != 1 {
		t.Fatalf("created group = %+v, error = %v", graph, err)
	}
	if template := graph.Templates[0]; template.Name != graph.Name ||
		template.Kind != "knowledge_graph" || template.Config["global_rules"] != "Tenant-specific rules" {
		t.Errorf("unexpected automatic template: %+v", template)
	}
	repeated, err := svc.CreatePipelineBuiltinGroup(ctx, "pipeline-a", "knowledge_graph")
	if err != nil || repeated.ID != graph.ID {
		t.Fatalf("repeat selection should reuse %s, got %+v, error = %v", graph.ID, repeated, err)
	}
	other, err := svc.CreatePipelineBuiltinGroup(ctx, "pipeline-b", "knowledge_graph")
	if err != nil || other.ID == graph.ID || other.Name != "另一条管道创建的" {
		t.Fatalf("other pipeline group = %+v, error = %v", other, err)
	}
	if _, err := svc.CreatePipelineBuiltinGroup(ctx, "workflow", "knowledge_graph"); !errors.Is(err, permission.ErrResourceNotFound) {
		t.Fatalf("workflow selection error = %v", err)
	}
	if _, err := svc.CreatePipelineBuiltinGroup(ctx, "other-tenant", "knowledge_graph"); err == nil {
		t.Fatal("created a group for another tenant's pipeline")
	}
}
