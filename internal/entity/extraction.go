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

import (
	"encoding/json"
	"time"
)

type ExtractionTemplate struct {
	ID     string          `gorm:"primaryKey;size:32" json:"id"`
	UserID string          `gorm:"size:32;uniqueIndex:idx_extract_owner_name" json:"-"`
	Name   string          `gorm:"size:100;uniqueIndex:idx_extract_owner_name" json:"name"`
	Config json.RawMessage `gorm:"serializer:json;type:longtext" json:"config"`
}

func (ExtractionTemplate) TableName() string { return "extraction_template" }

type ExtractionBatch struct {
	ID          string          `gorm:"primaryKey;size:32" json:"id"`
	UserID      string          `gorm:"size:32;index:idx_extract_history" json:"-"`
	KbID        string          `gorm:"size:32;index:idx_extract_history" json:"kb_id"`
	WorkspaceID string          `gorm:"size:32" json:"-"`
	TenantID    string          `gorm:"size:32" json:"-"`
	Config      json.RawMessage `gorm:"serializer:json;type:longtext" json:"config,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	Total       int             `json:"total"`
}

func (ExtractionBatch) TableName() string { return "extraction_batch" }

type ExtractionItem struct {
	ID      string          `gorm:"primaryKey;size:32" json:"-"`
	BatchID string          `gorm:"size:32;index" json:"-"`
	DocID   string          `gorm:"size:32" json:"doc_id"`
	Name    string          `gorm:"size:255" json:"name"`
	Ordinal int             `json:"-"`
	Status  string          `gorm:"size:16;index:idx_extract_pending" json:"status"`
	Lease   int64           `gorm:"index:idx_extract_pending" json:"-"`
	Result  json.RawMessage `gorm:"serializer:json;type:longtext" json:"result,omitempty"`
	Error   string          `gorm:"type:text" json:"error,omitempty"`
}

func (ExtractionItem) TableName() string { return "extraction_item" }

type DocumentExtraction struct {
	ID           string          `gorm:"primaryKey;size:32" json:"id"`
	DocID        string          `gorm:"size:32;uniqueIndex:idx_doc_extract_owner" json:"doc_id"`
	UserID       string          `gorm:"size:32;uniqueIndex:idx_doc_extract_owner" json:"-"`
	KbID         string          `gorm:"size:32;index" json:"kb_id"`
	TemplateID   string          `gorm:"size:32" json:"template_id,omitempty"`
	ReviewStatus string          `gorm:"size:32" json:"review_status"`
	Config       json.RawMessage `gorm:"serializer:json;type:longtext" json:"config"`
	Result       json.RawMessage `gorm:"serializer:json;type:longtext" json:"result"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

func (DocumentExtraction) TableName() string { return "document_extraction" }
