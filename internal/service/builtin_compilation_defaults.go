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
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type BuiltinCompilationCatalog struct {
	Templates []*BuiltinTemplate `json:"templates"`
	Editable  bool               `json:"editable"`
}

type BuiltinCompilationDefaultRequest struct {
	Description string         `json:"description"`
	Config      entity.JSONMap `json:"config" binding:"required"`
}

var ErrInvalidBuiltinCompilationDefault = errors.New("invalid builtin compilation default")

func loadConfigurableBuiltins() ([]*BuiltinTemplate, error) {
	templates, err := loadBuiltinTemplates()
	if err != nil {
		return nil, err
	}
	configurable := make([]*BuiltinTemplate, 0, len(templates))
	for _, template := range templates {
		if template.ID != template.Kind {
			continue
		}
		switch template.Kind {
		case "tree":
			// RAPTOR uses its own parameters. The YAML section stubs contain
			// blank placeholder fields and cannot be saved as a template group.
			delete(template.Config, "entity")
			delete(template.Config, "relation")
			fallthrough
		case "knowledge_graph", "mind_map", "page_index", "timeline", "wiki":
			configurable = append(configurable, template)
		}
	}
	return configurable, nil
}

// ResolveBuiltinCompiler applies only the running pipeline tenant's overrides.
// Model selection stays on the Compiler node.
func ResolveBuiltinCompiler(ctx context.Context, db *gorm.DB, tenantID, kind string) (*BuiltinTemplate, error) {
	templates, err := loadConfigurableBuiltins()
	if err != nil {
		return nil, err
	}
	for _, template := range templates {
		if template.Kind != kind {
			continue
		}
		var override entity.BuiltinCompilationDefault
		err := db.WithContext(ctx).Where("tenant_id = ? AND template_id = ?", tenantID, template.ID).Take(&override).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		applyBuiltinDefaultConfig(template.Config, override.Config)
		return template, nil
	}
	return nil, fmt.Errorf("builtin compiler %q unavailable", kind)
}

func (s *CompilationTemplateService) ListBuiltinDefaults(ctx context.Context) (*BuiltinCompilationCatalog, error) {
	tenantID, err := requireCurrentTenantID(ctx)
	if err != nil {
		return nil, err
	}
	editErr := permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantAdmin)
	if editErr != nil && !errors.Is(editErr, permission.ErrMembershipNotFound) {
		return nil, editErr
	}
	templates, err := loadConfigurableBuiltins()
	if err != nil {
		return nil, err
	}
	var overrides []entity.BuiltinCompilationDefault
	if err = dao.DB.WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&overrides).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]entity.BuiltinCompilationDefault, len(overrides))
	for _, override := range overrides {
		byID[override.TemplateID] = override
	}
	needsDefaultLLM := false
	for _, template := range templates {
		if override, ok := byID[template.ID]; ok {
			template.Description = override.Description
			applyBuiltinDefaultConfig(template.Config, override.Config)
		}
		if len(template.Config) > 0 {
			if _, ok := template.Config["llm_id"]; !ok {
				needsDefaultLLM = true
			}
		}
	}
	var defaultModelID string
	if needsDefaultLLM {
		defaultModelID = resolveDefaultChatModelID(ctx, tenantID)
	}
	for _, template := range templates {
		template.Config = applyConfigDefaultLLM(template.Config, defaultModelID)
	}
	return &BuiltinCompilationCatalog{Templates: s.sortBuiltins(templates), Editable: editErr == nil}, nil
}

func authorizeBuiltinDefaultChange(ctx context.Context, id string) (string, *BuiltinTemplate, error) {
	tenantID, err := requireCurrentTenantID(ctx)
	if err != nil {
		return "", nil, err
	}
	if err = permission.NewDatabaseChecker(dao.DB).CheckTenant(ctx, tenantID, permission.TenantAdmin); err != nil {
		return "", nil, err
	}
	templates, err := loadConfigurableBuiltins()
	if err != nil {
		return "", nil, err
	}
	for _, template := range templates {
		if template.ID == id {
			return tenantID, template, nil
		}
	}
	return "", nil, permission.ErrResourceNotFound
}

func builtinDefaultConfig(template *BuiltinTemplate, config entity.JSONMap) entity.JSONMap {
	override := make(entity.JSONMap)
	for key, value := range config {
		switch key {
		case "global_rules":
			override[key] = value
		case "raptor":
			if template.Kind == "tree" {
				override[key] = value
			}
		case "rechunk", "rechunk_rules":
			if template.Kind != "tree" && template.Kind != "wiki" {
				override[key] = value
			}
		case "entity", "relation":
			if template.Kind != "tree" {
				override[key] = value
			}
		case "mode", "instruction", "example", "synthesis", "claim", "concept":
			if template.Kind == "wiki" {
				override[key] = value
			}
		}
	}
	return override
}

func applyBuiltinDefaultConfig(config, override entity.JSONMap) {
	for key, value := range override {
		currentSection, section := config[key].(map[string]interface{})
		newSection, object := value.(map[string]interface{})
		if section && object && key != "synthesis" {
			maps.Copy(currentSection, newSection)
		} else {
			config[key] = value
		}
	}
}

func validateBuiltinDefaultConfig(kind string, config entity.JSONMap) error {
	// Validate the editor's JSON shape before applying overrides. Group
	// validation additionally checks requirements specific to each section.
	type section struct {
		Description string              `json:"description"`
		Fields      []map[string]string `json:"fields"`
	}
	var values struct {
		GlobalRules  string         `json:"global_rules"`
		Rechunk      bool           `json:"rechunk"`
		RechunkRules string         `json:"rechunk_rules"`
		Mode         *string        `json:"mode"`
		Instruction  string         `json:"instruction"`
		Example      string         `json:"example"`
		Synthesis    entity.JSONMap `json:"synthesis"`
		Entity       section        `json:"entity"`
		Relation     section        `json:"relation"`
		Claim        section        `json:"claim"`
		Concept      section        `json:"concept"`
		Raptor       *struct {
			Prompt              string   `json:"prompt"`
			ClaimPrompt         string   `json:"claim_prompt"`
			MaxToken            *int     `json:"max_token"`
			ClusteringThreshold *float64 `json:"clustering_threshold"`
			ClusteringRatio     *float64 `json:"clustering_ratio"`
			Rechunk             bool     `json:"rechunk"`
		} `json:"raptor"`
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &values); err != nil {
		return err
	}
	for _, key := range []string{"entity", "relation", "claim", "concept", "raptor"} {
		if value, exists := config[key]; exists && value == nil {
			return fmt.Errorf("%s must be an object", key)
		}
	}
	if kind == "wiki" && values.Mode != nil && *values.Mode != "entity" && *values.Mode != "topic" {
		return errors.New("wiki mode must be entity or topic")
	}
	if raptor := values.Raptor; raptor != nil {
		if raptor.MaxToken != nil && (*raptor.MaxToken < 512 || *raptor.MaxToken > 2048) {
			return errors.New("tree max_token must be between 512 and 2048")
		}
		for _, value := range []*float64{raptor.ClusteringThreshold, raptor.ClusteringRatio} {
			if value != nil && (*value < 0 || *value > 1) {
				return errors.New("tree clustering values must be between 0 and 1")
			}
		}
	}
	return nil
}

func (s *CompilationTemplateService) SaveBuiltinDefault(ctx context.Context, id string, request BuiltinCompilationDefaultRequest) error {
	tenantID, template, err := authorizeBuiltinDefaultChange(ctx, id)
	if err != nil {
		return err
	}
	override := builtinDefaultConfig(template, request.Config)
	if err := validateBuiltinDefaultConfig(template.Kind, override); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidBuiltinCompilationDefault, err)
	}
	applyBuiltinDefaultConfig(template.Config, override)
	if err := validateGroupPayload(&GroupRequest{
		Name: template.DisplayName, Description: request.Description,
		Templates: []*GroupTemplate{{Name: template.DisplayName, Kind: template.Kind, Config: template.Config}},
	}, true); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidBuiltinCompilationDefault, err)
	}

	row := entity.BuiltinCompilationDefault{
		TenantID: tenantID, TemplateID: id, Description: request.Description, Config: override,
	}
	return dao.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "template_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"description", "config"}),
	}).Create(&row).Error
}

func (s *CompilationTemplateService) ResetBuiltinDefault(ctx context.Context, id string) error {
	tenantID, _, err := authorizeBuiltinDefaultChange(ctx, id)
	if err != nil {
		return err
	}
	return dao.DB.WithContext(ctx).Where("tenant_id = ? AND template_id = ?", tenantID, id).
		Delete(&entity.BuiltinCompilationDefault{}).Error
}
