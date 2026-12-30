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

package document

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"

	"ragflow/internal/utility"
)

// Sentinel errors returned by File2DocumentService. Handlers map these to
// Python-compatible response codes/messages. Returning sentinels (instead of
// wrapped DAO/runtime errors) prevents internal DB details from leaking through
// the API response path.
var (
	// ErrLinkFileNotFound mirrors Python "File not found!".
	ErrLinkFileNotFound = errors.New("File not found!")
	// ErrLinkDatasetNotFound mirrors Python "Can't find this dataset!".
	ErrLinkDatasetNotFound = errors.New("Can't find this dataset!")
	// ErrLinkInternal is a generic, safe-to-expose internal failure.
	ErrLinkInternal = errors.New("Internal server error.")
)

// File2DocumentService handles linking files to datasets.
type File2DocumentService struct {
	fileDAO          *dao.FileDAO
	file2DocumentDAO *dao.File2DocumentDAO
	kbDAO            *dao.KnowledgebaseDAO
	userTenantDAO    *dao.UserTenantDAO
	documentSvc      *DocumentService
	documentDAO      *dao.DocumentDAO
}

// NewFile2DocumentService creates a File2DocumentService.
func NewFile2DocumentService() *File2DocumentService {
	return &File2DocumentService{
		fileDAO:          dao.NewFileDAO(),
		file2DocumentDAO: dao.NewFile2DocumentDAO(),
		kbDAO:            dao.NewKnowledgebaseDAO(),
		userTenantDAO:    dao.NewUserTenantDAO(),
		documentSvc:      NewDocumentService(),
		documentDAO:      dao.NewDocumentDAO(),
	}
}

// LinkToDatasetsRequest is the body for POST /files/link-to-datasets.
type LinkToDatasetsRequest struct {
	FileIDs []string `json:"file_ids"`
	KbIDs   []string `json:"kb_ids"`
}

// LinkToDatasets persists folder bindings and links existing files.
func (s *File2DocumentService) LinkToDatasets(ctx context.Context, req *LinkToDatasetsRequest, mode string) error {
	return s.linkToDatasets(ctx, req, mode, false)
}

// LinkUploadedFile applies the bindings of the actual destination, including nested uploads.
func (s *File2DocumentService) LinkUploadedFile(ctx context.Context, file *entity.File) error {
	kbs, err := s.fileDAO.FolderDatasets(ctx, dao.DB, file.TenantID, file.ParentID)
	if err != nil {
		return ErrLinkInternal
	}
	if len(kbs) == 0 {
		return nil
	}
	req := &LinkToDatasetsRequest{FileIDs: []string{file.ID}}
	for _, kb := range kbs {
		req.KbIDs = append(req.KbIDs, kb.ID)
	}
	return s.linkToDatasets(ctx, req, "add", true)
}

func (s *File2DocumentService) linkToDatasets(ctx context.Context, req *LinkToDatasetsRequest, mode string, parseNew bool) error {
	// ── 1. Validate files exist ───────────────────────────────────────────────
	files, err := s.fileDAO.GetByIDs(ctx, dao.DB, req.FileIDs)
	if err != nil {
		common.Warn("LinkToDatasets: GetByIDs failed", zap.Error(err))
		return ErrLinkInternal
	}
	filesSet := make(map[string]*entity.File, len(files))
	for _, f := range files {
		filesSet[f.ID] = f
	}
	for _, id := range req.FileIDs {
		if filesSet[id] == nil {
			return ErrLinkFileNotFound
		}
	}

	// ── 2. Validate KBs exist ────────────────────────────────────────────────
	kbMap := make(map[string]*entity.Knowledgebase, len(req.KbIDs))
	for _, kbID := range req.KbIDs {
		kb, err := s.kbDAO.GetByID(ctx, dao.DB, kbID)
		if err != nil || kb == nil {
			return ErrLinkDatasetNotFound
		}
		kbMap[kbID] = kb
	}

	// ── 3. Expand folders to leaf files, then deduplicate ─────────────────────
	checker := permission.NewDatabaseChecker(dao.DB)
	checkFileRead := func(file *entity.File) error {
		kind := permission.ResourceKindFile
		if file.Type == "folder" {
			kind = permission.ResourceKindFolder
		}
		if file.SourceType == entity.WorkbookSource {
			role, err := permission.WorkspaceRole(ctx, dao.DB, permission.UserIDFromContext(ctx), file.TenantID)
			if err != nil || role == permission.RoleViewer {
				return permission.ErrPermissionDenied
			}
			return checker.CheckResource(ctx, permission.ResourceRef{
				Kind: kind,
				ID:   file.ID,
			}, permission.OperationUpdate)
		}
		return checker.CheckResource(ctx, permission.ResourceRef{
			Kind: kind,
			ID:   file.ID,
		}, permission.OperationRead)
	}
	// Mixed folder + direct file inputs (or overlapping folders) can yield the
	// same leaf file more than once; dedupe so each file is converted exactly
	// once.
	expanded := make([]string, 0, len(req.FileIDs))
	var folders []string
	for _, id := range req.FileIDs {
		file := filesSet[id]
		if file.Type == "folder" {
			if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindFolder, ID: id}, permission.OperationUpdate); err != nil {
				_, permissionErr := permissionresponse.Normalize(err)
				return permissionErr
			}
			for _, kb := range kbMap {
				if kb.TenantID != file.TenantID {
					return permission.ErrPermissionDenied
				}
			}
			folders = append(folders, id)
			parseNew = true
			inner, err := s.getAllInnermostFileIDs(ctx, id)
			if err != nil {
				common.Warn("LinkToDatasets: folder expansion failed", zap.String("fileID", id), zap.Error(err))
				return ErrLinkInternal
			}
			expanded = append(expanded, inner...)
		} else {
			expanded = append(expanded, id)
		}
	}
	allFileIDs := dedupeStrings(expanded)

	// ── 4. Validate expanded file permissions ─────────────────────────────────
	for _, id := range allFileIDs {
		file, err := s.fileDAO.GetByID(ctx, dao.DB, id)
		if err != nil || file == nil {
			return ErrLinkFileNotFound
		}
		if err := checkFileRead(file); err != nil {
			_, permissionErr := permissionresponse.Normalize(err)
			return permissionErr
		}
	}

	// ── 5. Validate KB permissions ────────────────────────────────────────────
	for _, kb := range kbMap {
		if parseNew {
			if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: kb.ID}, permission.OperationRun); err != nil {
				return err
			}
		}
		if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: kb.ID}, permission.OperationUpdate); err != nil {
			_, permissionErr := permissionresponse.Normalize(err)
			return permissionErr
		}
	}

	return s.convertFiles(ctx, allFileIDs, folders, req.KbIDs, mode, kbMap, parseNew)
}

func (s *File2DocumentService) convertFiles(ctx context.Context, fileIDs, folders, kbIDs []string, mode string, kbMap map[string]*entity.Knowledgebase, parseNew bool) error {
	userID := permission.UserIDFromContext(ctx)
	kbIDs = dedupeStrings(kbIDs)
	tenantIDs := make([]string, 0, len(kbIDs))
	for _, id := range kbIDs {
		tenantIDs = append(tenantIDs, kbMap[id].TenantID)
	}
	tenantIDs = dedupeStrings(tenantIDs)
	sort.Strings(tenantIDs)
	var remove []string
	var pending []*entity.Document
	err := dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenants := make(map[string]*entity.Tenant, len(tenantIDs))
		for _, id := range tenantIDs {
			tenant, err := dao.LockActiveWorkspace(ctx, tx, id)
			if err != nil {
				return err
			}
			tenants[id] = tenant
		}
		for _, id := range dedupeStrings(folders) {
			folder, err := s.fileDAO.GetByID(ctx, tx, id)
			if err != nil || folder.Type != "folder" {
				return ErrLinkFileNotFound
			}
			if mode == "replace" {
				folder.FolderKBIDs = nil
			}
			folder.FolderKBIDs = dedupeStrings(append(folder.FolderKBIDs, kbIDs...))
			if err := tx.Model(folder).Select("FolderKBIDs").Updates(folder).Error; err != nil {
				return err
			}
		}
		for _, fileID := range fileIDs {
			file, err := s.fileDAO.GetByID(ctx, tx, fileID)
			if err != nil {
				return ErrLinkFileNotFound
			}
			mappings, err := s.file2DocumentDAO.GetByFileID(ctx, tx, fileID)
			if err != nil {
				return err
			}
			existing := make(map[string]bool)
			for _, mapping := range mappings {
				if mapping.DocumentID == nil {
					continue
				}
				doc, err := s.documentDAO.GetByID(ctx, tx, *mapping.DocumentID)
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				existing[doc.KbID] = true
				if mode == "replace" && kbMap[doc.KbID] == nil {
					ref := permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: doc.KbID}
					if err := permission.NewDatabaseChecker(tx).CheckResource(ctx, ref, permission.OperationUpdate); err != nil {
						return err
					}
					remove = append(remove, doc.ID)
				}
			}
			for _, kbID := range kbIDs {
				if existing[kbID] {
					continue
				}
				kb := kbMap[kbID]
				if err := dao.CheckWorkspaceStorage(ctx, tx, tenants[kb.TenantID], file.Size); err != nil {
					return err
				}
				name, err := common.UniqueFileName(file.Name, common.NameLimit255, func(candidate string) (bool, error) {
					return s.documentDAO.NameExistsInKB(ctx, tx, kbID, candidate)
				})
				if err != nil {
					return err
				}
				selection, config := resolveDocumentParser(ctx, kb, name, utility.FileType(file.Type), cloneParserConfigForDocument(kb.ParserConfig))
				parserID, pipelineID := parserSelectionColumns(selection)
				doc := &entity.Document{
					ID: common.GenerateUUID(), KbID: kbID, UserID: userID, CreatedBy: userID,
					ParserID: parserID, PipelineID: pipelineID, PipelineVersionID: kb.PipelineVersionID,
					ParserConfig: config, Type: file.Type, Name: &name, Suffix: strings.TrimPrefix(filepath.Ext(name), "."),
					Size: file.Size, Location: file.Location,
				}
				if err := s.documentSvc.insertDocument(ctx, tx, doc); err != nil {
					return err
				}
				if parseNew {
					pending = append(pending, doc)
				}
				if err := s.file2DocumentDAO.Create(ctx, tx, &entity.File2Document{
					ID: common.GenerateUUID(), FileID: &fileID, DocumentID: &doc.ID,
				}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		var coded *common.CodedError
		if errors.As(err, &coded) || errors.Is(err, ErrLinkFileNotFound) {
			return err
		}
		if code, normalized := permissionresponse.Normalize(err); code == common.CodeForbidden || code == common.CodeUnauthorized {
			return normalized
		}
		common.Warn("LinkToDatasets: conversion failed", zap.Error(err))
		return ErrLinkInternal
	}
	for _, id := range dedupeStrings(remove) {
		if err := s.documentSvc.RemoveDocumentKeepFile(ctx, id); err != nil {
			common.Warn("LinkToDatasets: remove old document failed", zap.Error(err))
			return ErrLinkInternal
		}
		if err := s.file2DocumentDAO.DeleteByDocumentID(ctx, dao.DB, id); err != nil {
			common.Warn("LinkToDatasets: remove old document link failed", zap.Error(err))
			return ErrLinkInternal
		}
	}
	var parseErr error
	for _, doc := range pending {
		if err := s.documentSvc.StartParseDocuments(ctx, doc, kbMap[doc.KbID], StartParseOptions{}); err != nil {
			common.Warn("Folder document enqueue failed", zap.String("document_id", doc.ID), zap.Error(err))
			parseErr = ErrLinkInternal
		}
	}
	return parseErr
}

// getAllInnermostFileIDs recursively collects all non-folder file IDs under a folder.
// Mirrors Python FileService.get_all_innermost_file_ids.
func (s *File2DocumentService) getAllInnermostFileIDs(ctx context.Context, folderID string) ([]string, error) {
	children, err := s.fileDAO.ListByParentID(ctx, dao.DB, folderID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, child := range children {
		if child.Type == "folder" {
			sub, err := s.getAllInnermostFileIDs(ctx, child.ID)
			if err != nil {
				return nil, err
			}
			ids = append(ids, sub...)
		} else {
			ids = append(ids, child.ID)
		}
	}
	return ids, nil
}

// dedupeStrings returns the input slice with duplicates removed, preserving the
// first-seen order.
func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
