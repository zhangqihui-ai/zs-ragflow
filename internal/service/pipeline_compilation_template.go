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
	"strings"
	"unicode/utf8"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreatePipelineBuiltinGroup materializes a tenant's built-in template for a
// specific pipeline. Repeated selections of the same template reuse its group.
func (s *CompilationTemplateGroupService) CreatePipelineBuiltinGroup(ctx context.Context, pipelineID, templateID string) (*GroupListItem, error) {
	tenantID, err := requireCurrentTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if err := permission.NewDatabaseChecker(dao.DB).CheckResource(ctx, permission.ResourceRef{
		Kind: permission.ResourceKindCanvas, ID: pipelineID,
	}, permission.OperationUpdate); err != nil {
		return nil, err
	}
	catalog, err := NewCompilationTemplateService().ListBuiltinDefaults(ctx)
	if err != nil {
		return nil, err
	}
	var template *BuiltinTemplate
	for _, item := range catalog.Templates {
		if item.ID == templateID {
			template = item
			break
		}
	}
	if template == nil {
		return nil, permission.ErrResourceNotFound
	}

	group := &entity.CompilationTemplateGroup{
		TenantID: tenantID, UserID: permission.UserIDFromContext(ctx),
		SourcePipelineID: &pipelineID, SourceBuiltinID: &templateID,
	}
	err = dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize the lookup and insert for all selections on this pipeline.
		var pipeline entity.UserCanvas
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "title", "user_id", "tenant_id", "canvas_category").
			Take(&pipeline, "id = ?", pipelineID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return permission.ErrResourceNotFound
		}
		if err != nil {
			return err
		}
		if pipeline.EffectiveTenantID() != tenantID || pipeline.CanvasCategory != "dataflow_canvas" {
			return permission.ErrResourceNotFound
		}
		existing, err := s.groupDAO.FindPipelineBuiltin(ctx, tx, tenantID, pipelineID, templateID)
		if err != nil {
			return err
		}
		if existing != nil {
			group = existing
			return nil
		}

		title := strings.TrimSpace(derefString(pipeline.Title))
		const suffix = "创建的"
		const maxTitle = common.NameLimit128 - 3
		if utf8.RuneCountInString(title) > maxTitle {
			title = strings.TrimRight(string([]rune(title)[:maxTitle]), " ")
		}
		name := title + suffix
		return s.insertGroup(ctx, tx, group, &GroupRequest{
			Name: name, Description: template.Description,
			Templates: []*GroupTemplate{{
				Name: name, Description: template.Description, Kind: template.Kind, Config: template.Config,
			}},
		})
	})
	if err != nil {
		return nil, err
	}
	return s.buildGroupItem(ctx, tenantID, group)
}
