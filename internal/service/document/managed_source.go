package document

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service"
	"ragflow/internal/storage"
	syncerconnector "ragflow/internal/syncer/connector"
	"ragflow/internal/utility"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type managedParse struct {
	doc   entity.Document
	kb    entity.Knowledgebase
	rerun bool
	auto  bool
}

const maxManagedFolderDepth = 16

func splitManagedRelativePath(src syncerconnector.SourceDocument) ([]string, string) {
	parts := strings.Split(src.SemanticIdentifier, "/")
	if len(parts) < 2 {
		return nil, syncDocumentFilename(src.SemanticIdentifier, src.Extension, src.SourceID)
	}
	var dirs []string
	for _, raw := range parts[:len(parts)-1] {
		seg := strings.TrimSpace(syncFilenameUnsafeRE.ReplaceAllString(raw, "_"))
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		if len([]rune(seg)) > 128 {
			seg = string([]rune(seg)[:128])
		}
		if strings.EqualFold(seg, "skills") || strings.EqualFold(seg, ".knowledgebase") {
			seg += "_dir"
		}
		dirs = append(dirs, seg)
		if len(dirs) >= maxManagedFolderDepth {
			break
		}
	}
	last := strings.TrimSpace(parts[len(parts)-1])
	return dirs, syncDocumentFilename(last, src.Extension, src.SourceID)
}

// Serialize publication with cancellation. Staged blobs are invisible until commit.
func (s *DocumentService) upsertManagedSource(ctx context.Context, in service.DocumentUpsertInput) (service.DocumentUpsertResult, error) {
	result := service.DocumentUpsertResult{DocID: in.DocumentID, Action: service.DocumentActionSkipped}
	c := in.TaskContext.Connector
	src := in.SourceDocument
	if src.SourceID == "" || c.TargetFolderID == "" || c.UserID == "" {
		return result, errors.New("missing managed source identity")
	}
	ctx = permission.WithIdentity(ctx, c.UserID, c.TenantID)
	store := storage.GetStorageFactory().GetStorage()
	if store == nil {
		return result, errors.New("storage unavailable")
	}
	dirs, name := splitManagedRelativePath(src)
	digest := contentHashHex(src.Blob)
	key := in.DocumentID + "-" + digest + filepath.Ext(name)
	unlock, err := acquireSyncDocumentLock(ctx, in.DocumentID)
	if err != nil {
		return result, err
	}
	defer unlock()
	var work []managedParse
	var previous string
	var staged bool
	targetParentID := c.TargetFolderID
	err = dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var task entity.SyncLogs
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND connector_id = ? AND status = ?", in.TaskContext.Task.ID, c.ID, dao.SyncStatusRunning).First(&task).Error; err != nil {
			return err
		}
		var folder entity.File
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND type = ?", c.TargetFolderID, c.TenantID, "folder").First(&folder).Error; err != nil {
			return err
		}
		checker := permission.NewDatabaseChecker(tx)
		if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindFolder, ID: folder.ID}, permission.OperationCreate); err != nil {
			return err
		}
		targetParentID = folder.ID
		for _, dirName := range dirs {
			var sub entity.File
			err := tx.Where("tenant_id = ? AND parent_id = ? AND name = ? AND type = ?", c.TenantID, targetParentID, dirName, "folder").First(&sub).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				sub = entity.File{
					ID:          common.GenerateToken(),
					ParentID:    targetParentID,
					TenantID:    c.TenantID,
					UserID:      c.UserID,
					CreatedBy:   c.UserID,
					Name:        dirName,
					Type:        "folder",
					ConnectorID: c.ID,
				}
				if err := tx.Create(&sub).Error; err != nil {
					return err
				}
				if err := checker.GrantResourceOwner(ctx, permission.ResourceRef{Kind: permission.ResourceKindFolder, ID: sub.ID}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			targetParentID = sub.ID
		}
		var f entity.File
		err := tx.Where("id = ?", in.DocumentID).First(&f).Error
		fresh := errors.Is(err, gorm.ErrRecordNotFound)
		if err != nil && !fresh {
			return err
		}
		if fresh {
			unique, err := common.UniqueFileName(name, common.NameLimit255, func(v string) (bool, error) {
				return dao.NewFileDAO().NameExists(ctx, tx, v, targetParentID, c.TenantID, "")
			})
			if err != nil {
				return err
			}
			f = entity.File{ID: in.DocumentID, ParentID: targetParentID, TenantID: c.TenantID, UserID: c.UserID, CreatedBy: c.UserID, Name: unique, Type: string(utility.FilenameType(name)), ConnectorID: c.ID}
		} else if f.ConnectorID != c.ID || f.TenantID != c.TenantID {
			return errors.New("file ownership mismatch")
		}
		if f.Location != nil {
			previous = *f.Location
		}
		if f.ParentID != targetParentID {
			// Explicitly moved files remain available at their previous location without failing future sync runs.
			result.Action = service.DocumentActionSkipped
			result.Targets = append(result.Targets, entity.SyncLogTarget{
				ID:     f.ParentID,
				Name:   "已移出同步目录",
				Action: "retained",
			})
			return nil
		}
		if previous != key {
			tenant, err := dao.LockActiveWorkspace(ctx, tx, c.TenantID)
			if err != nil {
				return err
			}
			if err = dao.CheckWorkspaceStorage(ctx, tx, tenant, int64(len(src.Blob))-f.Size); err != nil {
				return err
			}
			if err = store.Put(ctx, targetParentID, key, src.Blob); err != nil {
				return err
			}
			staged = true
			f.Location = &key
			f.Size = int64(len(src.Blob))
			if fresh {
				if err = tx.Create(&f).Error; err != nil {
					return err
				}
				if err = checker.GrantResourceOwner(ctx, permission.ResourceRef{Kind: permission.ResourceKindFile, ID: f.ID}); err != nil {
					return err
				}
				result.Action = service.DocumentActionAdded
			} else {
				if err = tx.Model(&f).Updates(map[string]any{"location": key, "size": f.Size}).Error; err != nil {
					return err
				}
				result.Action = service.DocumentActionUpdated
			}
		}
		var links []entity.Connector2Kb
		if err = tx.Where("connector_id = ?", c.ID).Find(&links).Error; err != nil {
			return err
		}
		bindings, err := dao.NewFileDAO().FolderDatasets(ctx, tx, c.TenantID, targetParentID)
		if err != nil {
			return err
		}
		inherited := make(map[string]bool, len(bindings))
		for _, kb := range bindings {
			inherited[kb.ID] = true
			links = append(links, entity.Connector2Kb{KbID: kb.ID, AutoParse: "1"})
		}
		seen := make(map[string]bool)
		for _, link := range links {
			if seen[link.KbID] {
				continue
			}
			seen[link.KbID] = true
			var kb entity.Knowledgebase
			if err := tx.Where("id = ? AND tenant_id = ?", link.KbID, c.TenantID).First(&kb).Error; err != nil {
				return err
			}
			if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: kb.ID}, permission.OperationUpdate); err != nil {
				return err
			}
			var doc entity.Document
			err := tx.Model(&entity.Document{}).Joins("JOIN file2document ON file2document.document_id = document.id").Where("file2document.file_id = ? AND document.kb_id = ?", f.ID, kb.ID).First(&doc).Error
			insert := errors.Is(err, gorm.ErrRecordNotFound)
			if err != nil && !insert {
				return err
			}
			target := entity.SyncLogTarget{ID: kb.ID, Name: kb.Name, DocumentID: doc.ID, Action: service.DocumentActionSkipped}
			localBinding := inherited[kb.ID] && doc.SourceType == "local"
			if !insert && doc.SourceType != in.SourceType && !localBinding {
				target.Action = "retained"
				result.Targets = append(result.Targets, target)
				continue
			}
			// Files linked before folder bindings share the content-addressed object
			// with the document but have no document fingerprint.
			if !insert && ((localBinding && doc.Location != nil && *doc.Location == key) || (doc.ContentHash != nil && *doc.ContentHash == digest)) {
				result.Targets = append(result.Targets, target)
				continue
			}
			target.Action = service.DocumentActionUpdated
			if insert {
				target.Action = service.DocumentActionAdded
				docName, err := common.UniqueFileName(f.Name, common.NameLimit255, func(v string) (bool, error) { return s.documentDAO.NameExistsInKB(ctx, tx, kb.ID, v) })
				if err != nil {
					return err
				}
				selection, config := resolveDocumentParser(ctx, &kb, docName, utility.FileType(f.Type), cloneParserConfigForDocument(kb.ParserConfig))
				parser, pipeline := parserSelectionColumns(selection)
				doc = entity.Document{ID: common.GenerateToken(), KbID: kb.ID, CreatedBy: c.UserID, UserID: c.UserID, ParserID: parser, PipelineID: pipeline, PipelineVersionID: kb.PipelineVersionID, ParserConfig: config, SourceType: in.SourceType, Type: f.Type, Name: &docName, Suffix: strings.TrimPrefix(filepath.Ext(docName), "."), Size: f.Size, Location: &key}
				if err := s.insertDocument(ctx, tx, &doc); err != nil {
					return err
				}
				if err := tx.Create(&entity.File2Document{ID: common.GenerateToken(), FileID: &f.ID, DocumentID: &doc.ID}).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Model(&doc).Updates(map[string]any{"location": key, "size": f.Size, "content_hash": "", "source_type": in.SourceType}).Error; err != nil {
					return err
				}
				doc.SourceType = in.SourceType
				doc.Location = &key
				doc.Size = f.Size
			}
			target.DocumentID = doc.ID
			result.Targets = append(result.Targets, target)
			work = append(work, managedParse{doc, kb, !insert, inherited[kb.ID] || link.AutoParse != "0"})
		}
		return nil
	})
	if err != nil {
		if staged {
			_ = store.Remove(context.WithoutCancel(ctx), targetParentID, key)
		}
		return service.DocumentUpsertResult{}, err
	}
	if staged && previous != "" {
		_ = store.Remove(ctx, targetParentID, previous)
	}
	for _, w := range work {
		in.TaskContext.Knowledgebase = w.kb
		in.AutoParse = w.auto
		if err := s.afterSyncDocumentUpsert(ctx, in, &w.doc, w.rerun, digest); err != nil {
			return result, fmt.Errorf("知识库 %s 处理失败: %w", w.kb.Name, err)
		}
	}
	return result, nil
}
