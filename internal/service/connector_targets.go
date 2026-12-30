package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

// ConnectorTargets is supplied only on explicit edits from the source manager.
type ConnectorTargets struct {
	AutoFolder bool     `json:"auto_folder,omitempty"`
	FolderID   string   `json:"folder_id"`
	KBIDs      []string `json:"kb_ids"`
}

func sanitizeAutoFolderName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	if name == "" {
		name = "外部同步"
	}
	if strings.EqualFold(name, "skills") || strings.EqualFold(name, ".knowledgebase") {
		name += "_sync"
	}
	return name
}

func (targets *ConnectorTargets) apply(ctx context.Context, tx *gorm.DB, c *entity.Connector) error {
	if targets == nil {
		return nil
	}
	if !c.IsSQLSource() && !targets.AutoFolder && targets.FolderID == "" && len(targets.KBIDs) == 0 {
		return fmt.Errorf("请选择目录或知识库")
	}
	switch c.Source {
	case "mysql", "postgresql":
		if targets.FolderID != "" || targets.AutoFolder {
			return fmt.Errorf("数据库仅支持知识库目标")
		}
	case "feishu_wiki", "confluence", "s3", "minio", "github", "gitlab", "outlook", "imap", "rest_api":
	default:
		return fmt.Errorf("该连接类型不支持文档目录")
	}
	checker := permission.NewDatabaseChecker(tx)
	if targets.AutoFolder && targets.FolderID == "" {
		root, err := dao.NewFileDAO().GetRootFolder(ctx, tx, c.TenantID)
		if err != nil {
			return fmt.Errorf("获取根目录失败: %w", err)
		}
		if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindFolder, ID: root.ID}, permission.OperationCreate); err != nil {
			return err
		}
		baseName := sanitizeAutoFolderName(c.Name)
		folderName, err := common.UniqueFileName(baseName, common.NameLimit255, func(v string) (bool, error) {
			return dao.NewFileDAO().NameExists(ctx, tx, v, root.ID, c.TenantID, "")
		})
		if err != nil {
			return err
		}
		folder := &entity.File{
			ID:        common.GenerateToken(),
			ParentID:  root.ID,
			TenantID:  c.TenantID,
			UserID:    c.UserID,
			CreatedBy: c.UserID,
			Name:      folderName,
			Type:      "folder",
		}
		if err := tx.Create(folder).Error; err != nil {
			return err
		}
		if err := checker.GrantResourceOwner(ctx, permission.ResourceRef{Kind: permission.ResourceKindFolder, ID: folder.ID}); err != nil {
			return err
		}
		targets.FolderID = folder.ID
		c.TargetFolderID = folder.ID
		if err := tx.Model(&entity.Connector{}).Where("id = ?", c.ID).Update("target_folder_id", folder.ID).Error; err != nil {
			return err
		}
	}
	if targets.FolderID != "" {
		var folder entity.File
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND type = ?", targets.FolderID, c.TenantID, "folder").First(&folder).Error; err != nil {
			return fmt.Errorf("目标目录不可用")
		}
		if folder.SourceType == "knowledgebase" || strings.EqualFold(folder.Name, "skills") || strings.EqualFold(folder.Name, ".knowledgebase") {
			return permission.ErrPermissionDenied
		}
		if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindFolder, ID: folder.ID}, permission.OperationCreate); err != nil {
			return err
		}
	}
	var links []entity.Connector2Kb
	if err := tx.Where("connector_id = ?", c.ID).Find(&links).Error; err != nil {
		return err
	}
	existing := map[string]bool{}
	for _, link := range links {
		existing[link.KbID] = true
	}
	wanted := map[string]bool{}
	for _, id := range targets.KBIDs {
		if id == "" {
			return fmt.Errorf("知识库 ID 不能为空")
		}
		wanted[id] = true
	}
	for id := range existing {
		if !wanted[id] {
			wanted[id] = false
		}
	}
	for id, keep := range wanted {
		var kb entity.Knowledgebase
		err := tx.Where("id = ? AND tenant_id = ?", id, c.TenantID).First(&kb).Error
		// Only an existing link on this connector may be removed without a target.
		if errors.Is(err, gorm.ErrRecordNotFound) && existing[id] && !keep {
			if err := tx.Where("connector_id = ? AND kb_id = ?", c.ID, id).Delete(&entity.Connector2Kb{}).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("目标知识库不可用")
		}
		if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: id}, permission.OperationUpdate); err != nil {
			return err
		}
		if keep == existing[id] {
			continue
		}
		if keep {
			if err := tx.Create(&entity.Connector2Kb{ID: common.GenerateToken(), ConnectorID: c.ID, KbID: id, AutoParse: "1"}).Error; err != nil {
				return err
			}
		} else if err := tx.Where("connector_id = ? AND kb_id = ?", c.ID, id).Delete(&entity.Connector2Kb{}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *ConnectorService) saveSource(ctx context.Context, c *entity.Connector, targets *ConnectorTargets, updates map[string]any) error {
	if raw, ok := updates["config"].(entity.ConnectorConfig); ok && c.IsSQLSource() {
		if c.CatalogJSON == nil || fmt.Sprint(raw["host"]) != fmt.Sprint(c.Config["host"]) || fmt.Sprint(raw["port"]) != fmt.Sprint(c.Config["port"]) || fmt.Sprint(raw["database"]) != fmt.Sprint(c.Config["database"]) {
			next := entity.Connector{Source: c.Source, Config: raw}
			if err := initializeDatabaseCatalog(ctx, &next); err != nil {
				return err
			}
			updates["catalog_json"] = next.CatalogJSON
		}
	}
	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if targets != nil {
			if err := s.connectorDAO.CancelRunningOrScheduledLogs(ctx, tx, c.ID); err != nil {
				return err
			}
			if err := targets.apply(ctx, tx, c); err != nil {
				return err
			}
			updates["reset_at"] = time.Now().UnixMilli()
			updates["target_folder_id"] = targets.FolderID
			updates["status"] = string(entity.TaskStatusCancel)
		}
		if c.IsSQLSource() {
			if _, ok := updates["config"]; ok {
				if err := s.connectorDAO.CancelRunningOrScheduledLogs(ctx, tx, c.ID); err != nil {
					return err
				}
				updates["status"] = dao.SyncStatusCancel
				updates["reset_at"] = time.Now().UnixMilli()
			}
			updates["catalog_version"] = c.CatalogVersion + 1
			result := tx.Model(&entity.Connector{}).Where("id = ? AND catalog_version = ?", c.ID, c.CatalogVersion).Updates(updates)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errOldCatalog
			}
			return nil
		}
		return s.connectorDAO.UpdateByID(ctx, tx, c.ID, updates)
	})
}
