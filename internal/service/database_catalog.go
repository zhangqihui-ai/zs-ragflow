package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	driver "ragflow/internal/syncer/connector"

	"gorm.io/gorm"
)

var errOldCatalog = errors.New("结构或配置已变更，请重新加载后再保存")
var ErrPreviewVersion = errors.New("表结构或配置已更新，请重新获取预览")

type CatalogView struct {
	entity.DatabaseCatalog
	Scope     string            `json:"scope"`
	Selected  []string          `json:"selected"`
	Query     bool              `json:"query"`
	Changes   []string          `json:"changes"`
	Signature string            `json:"signature"`
	Last      map[string]string `json:"last"`
	ReadOnly  bool              `json:"read_only"`
}
type CatalogEdit struct {
	Version   int64                    `json:"version"`
	Signature string                   `json:"signature"`
	Refresh   bool                     `json:"refresh"`
	Tables    []entity.CatalogTable    `json:"tables"`
	Relations []entity.CatalogRelation `json:"relations"`
	Scope     string                   `json:"scope"`
	Selected  []string                 `json:"selected"`
	KBIDs     *[]string                `json:"kb_ids"`
}

func databaseAccess(ctx context.Context, id string, op permission.Operation) (*entity.Connector, bool, error) {
	tenant, err := requireCurrentTenantID(ctx)
	if err != nil {
		return nil, false, permission.ErrPermissionDenied
	}
	c, err := dao.NewConnectorDAO().GetByID(ctx, dao.DB, id)
	if err != nil || c.TenantID != tenant || !c.IsSQLSource() {
		return nil, false, permission.ErrResourceNotFound
	}
	checker := permission.NewDatabaseChecker(dao.DB)
	ref := permission.ResourceRef{Kind: permission.ResourceKindConnector, ID: id}
	if err := checker.CheckResource(ctx, ref, op); err != nil {
		return nil, false, permission.ErrPermissionDenied
	}
	role, err := permission.WorkspaceRole(ctx, dao.DB, permission.UserIDFromContext(ctx), tenant)
	if err != nil {
		return nil, false, permission.ErrPermissionDenied
	}
	viewer := role == permission.RoleViewer || checker.CheckResource(ctx, ref, permission.OperationUpdate) != nil
	if viewer && op != permission.OperationUse {
		return nil, false, permission.ErrPermissionDenied
	}
	return c, viewer, nil
}
func databaseDriver(c *entity.Connector) (driver.Connector, error) {
	cfg, err := common.DecryptConnectorCredentials(c.Config)
	if err != nil {
		return nil, errors.New("无法读取数据库凭据")
	}
	return newConnectorRegistry().OpenFromConfig(c.Source, cfg)
}
func schemaSignature(cat entity.DatabaseCatalog) string {
	// Row estimates can change between checking and accepting a schema change.
	tables := append([]entity.CatalogTable(nil), cat.Tables...)
	for i := range tables {
		tables[i].Rows = nil
	}
	cat.Tables = tables
	raw, _ := json.Marshal(cat)
	return Hash128(string(raw))
}
func mergeCatalog(old, live entity.DatabaseCatalog, initialColumns map[string]bool) (entity.DatabaseCatalog, []string) {
	live.Version = old.Version
	var changes []string
	tables := map[string]entity.CatalogTable{}
	for _, t := range old.Tables {
		tables[t.Name] = t
	}
	for i := range live.Tables {
		t := &live.Tables[i]
		prev, known := tables[t.Name]
		t.Label, t.Note = prev.Label, prev.Note
		if !known || prev.Missing {
			changes = append(changes, "新增表 "+t.Name)
		}
		fields := map[string]entity.CatalogField{}
		for _, f := range prev.Fields {
			fields[f.Name] = f
		}
		for j := range t.Fields {
			f := &t.Fields[j]
			before, ok := fields[f.Name]
			if !ok {
				if known {
					f.Enabled = false
					f.Preview = "hide"
					changes = append(changes, "新增字段 "+t.Name+"."+f.Name)
				}
				if !known && len(initialColumns) > 0 {
					f.Enabled = initialColumns[f.Name]
				}
				continue
			}
			f.Label, f.Note, f.Enabled, f.Preview = before.Label, before.Note, before.Enabled, before.Preview
			if before.Missing {
				changes = append(changes, "恢复字段 "+t.Name+"."+f.Name)
			}
			if before.Type != f.Type || before.PK != f.PK || before.Nullable != f.Nullable || before.Comment != f.Comment {
				changes = append(changes, fmt.Sprintf("字段变更 %s.%s · %s → %s", t.Name, f.Name, before.Type, f.Type))
			}
			delete(fields, f.Name)
		}
		for _, f := range prev.Fields {
			if _, ok := fields[f.Name]; ok {
				if !f.Missing {
					changes = append(changes, "移除字段 "+t.Name+"."+f.Name)
				}
				f.Missing = true
				t.Fields = append(t.Fields, f)
			}
		}
		if known && prev.Comment != t.Comment {
			changes = append(changes, "注释变更 "+t.Name)
		}
		delete(tables, t.Name)
	}
	for _, t := range old.Tables {
		if _, ok := tables[t.Name]; ok {
			if !t.Missing {
				changes = append(changes, "移除表 "+t.Name)
			}
			t.Missing = true
			live.Tables = append(live.Tables, t)
		}
	}
	var physical []entity.CatalogRelation
	for _, r := range old.Relations {
		if r.Physical {
			physical = append(physical, r)
		}
	}
	if len(physical) != len(live.Relations) || len(physical) > 0 && !reflect.DeepEqual(physical, live.Relations) {
		changes = append(changes, fmt.Sprintf("物理外键变化 %d → %d", len(physical), len(live.Relations)))
	}
	valid := catalogEndpoints(live)
	previous := catalogEndpoints(old)
	for _, r := range old.Relations {
		if !r.Physical {
			if previous[[2]string{r.From, r.Field}] && previous[[2]string{r.To, r.Ref}] && (!valid[[2]string{r.From, r.Field}] || !valid[[2]string{r.To, r.Ref}]) {
				changes = append(changes, "关系失效 "+r.From+"."+r.Field+" → "+r.To+"."+r.Ref)
			}
			live.Relations = append(live.Relations, r)
		}
	}
	return live, changes
}
func catalogEndpoints(cat entity.DatabaseCatalog) map[[2]string]bool {
	fields := map[[2]string]bool{}
	for _, t := range cat.Tables {
		for _, f := range t.Fields {
			fields[[2]string{t.Name, f.Name}] = !t.Missing && !f.Missing
		}
	}
	return fields
}
func inspectDatabase(ctx context.Context, c *entity.Connector, refresh bool) (CatalogView, error) {
	cat, err := c.DatabaseCatalog()
	if err != nil {
		return CatalogView{}, errors.New("无法读取已保存的表结构")
	}
	view := CatalogView{DatabaseCatalog: cat, Selected: []string{}, Last: map[string]string{}}
	scope, names := entity.DatabaseSelection(c.Config)
	view.Scope = scope
	for name := range names {
		view.Selected = append(view.Selected, name)
	}
	q, _ := c.Config["query"].(string)
	view.Query = strings.TrimSpace(q) != ""
	if refresh || c.CatalogJSON == nil {
		conn, err := databaseDriver(c)
		if err != nil {
			return view, err
		}
		live, err := driver.InspectCatalog(ctx, conn)
		if err != nil {
			return view, errors.New("读取表结构失败，请检查数据库连接和目录读取权限")
		}
		initialColumns := map[string]bool{}
		if c.CatalogJSON == nil && c.Source == "mysql" && c.Config["sync_mode"] != "row" && !view.Query {
			_, initialColumns = entity.DatabaseSelection(map[string]any{"tables": c.Config["content_columns"]})
		}
		view.DatabaseCatalog, view.Changes = mergeCatalog(cat, live, initialColumns)
	}
	view.Signature = schemaSignature(view.DatabaseCatalog)
	return view, nil
}
func DatabaseSchema(ctx context.Context, id string, refresh bool) (CatalogView, error) {
	c, readonly, err := databaseAccess(ctx, id, permission.OperationUse)
	if err != nil {
		return CatalogView{}, err
	}
	if readonly && (refresh || c.CatalogJSON == nil) {
		return CatalogView{}, permission.ErrPermissionDenied
	}
	v, err := inspectDatabase(ctx, c, refresh)
	if err != nil {
		return v, err
	}
	v.ReadOnly = readonly
	var logs []entity.SyncLogs
	if err := dao.DB.WithContext(ctx).Select("update_date", "sync_detail").Where("connector_id = ? AND task_type = ? AND status = ? AND sync_detail IS NOT NULL", id, dao.TaskTypeSync, dao.SyncStatusDone).Order("update_time desc").Limit(30).Find(&logs).Error; err != nil {
		return v, errors.New("读取同步历史失败")
	}
	for _, l := range logs {
		var d entity.SyncLogDetail
		if l.UpdateDate == nil || l.SyncDetail == nil || json.Unmarshal([]byte(*l.SyncDetail), &d) != nil {
			continue
		}
		for _, item := range d.Items {
			if item.Table != "" && v.Last[item.Table] == "" {
				v.Last[item.Table] = l.UpdateDate.Format("2006-01-02 15:04")
			}
		}
	}
	return v, nil
}
func DatabaseRows(ctx context.Context, id, table, word string, page, size int, version int64) (driver.Sample, error) {
	c, _, err := databaseAccess(ctx, id, permission.OperationRead)
	if err != nil {
		return driver.Sample{}, err
	}
	if version != c.CatalogVersion {
		return driver.Sample{}, ErrPreviewVersion
	}
	v, err := inspectDatabase(ctx, c, false)
	if err != nil {
		return driver.Sample{}, err
	}
	for _, t := range v.Tables {
		if t.Name == table && !t.Missing {
			conn, err := databaseDriver(c)
			if err != nil {
				return driver.Sample{}, err
			}
			out, err := driver.PreviewTable(ctx, conn, t, word, page, size)
			if err != nil {
				return driver.Sample{}, errors.New("预览失败，请检查字段可见性、查询超时或表结构变化")
			}
			return out, nil
		}
	}
	return driver.Sample{}, errors.New("未找到该表，请检查结构变化")
}

func editCatalog(v *CatalogView, req CatalogEdit) error {
	if req.Version != v.Version || req.Signature != v.Signature {
		return errOldCatalog
	}
	if req.Scope != "all" && req.Scope != "selected" && req.Scope != "except" {
		return errors.New("请选择有效的同步范围")
	}
	if v.Query && (req.Scope != v.Scope || !equalSet(req.Selected, v.Selected)) {
		return errors.New("自定义 SQL 已生效，选表范围不可编辑")
	}
	if len(req.Tables) != len(v.Tables) {
		return errOldCatalog
	}
	for i, p := range req.Tables {
		t := &v.Tables[i]
		if t.Name != p.Name || len(t.Fields) != len(p.Fields) {
			return errOldCatalog
		}
		if len(p.Label) > 512 || len(p.Note) > 8192 {
			return errors.New("表名或备注过长")
		}
		t.Label, t.Note = p.Label, p.Note
		for j, a := range p.Fields {
			f := &t.Fields[j]
			if f.Name != a.Name {
				return errOldCatalog
			}
			switch a.Preview {
			case "show", "hide", "mask":
			default:
				return errors.New("无效预览策略")
			}
			if len(a.Label) > 512 || len(a.Note) > 8192 {
				return errors.New("字段名或备注过长")
			}
			if v.Query && a.Enabled != f.Enabled {
				return errors.New("SQL 模式请配置结果列")
			}
			f.Label, f.Note, f.Enabled, f.Preview = a.Label, a.Note, a.Enabled, a.Preview
		}
	}
	valid := catalogEndpoints(v.DatabaseCatalog)
	existing := map[entity.CatalogRelation]bool{}
	seen := map[[4]string]bool{}
	var links []entity.CatalogRelation
	for _, r := range v.Relations {
		if r.Physical {
			links = append(links, r)
			seen[[4]string{r.From, r.Field, r.To, r.Ref}] = true
		} else {
			existing[r] = true
		}
	}
	for _, r := range req.Relations {
		if r.Physical {
			continue
		}
		if (!valid[[2]string{r.From, r.Field}] || !valid[[2]string{r.To, r.Ref}]) && !existing[r] {
			return errors.New("关系必须引用当前连接的有效字段")
		}
		if r.From == r.To && r.Field == r.Ref {
			return errors.New("不能关联同一字段")
		}
		key := [4]string{r.From, r.Field, r.To, r.Ref}
		if seen[key] || seen[[4]string{r.To, r.Ref, r.From, r.Field}] {
			return errors.New("已存在相同或反向关系")
		}
		if (r.Kind != "1:1" && r.Kind != "1:N" && r.Kind != "N:1") || len(r.Note) > 4096 {
			return errors.New("关系类型或说明无效")
		}
		seen[key] = true
		links = append(links, r)
	}
	if links == nil {
		links = []entity.CatalogRelation{}
	}
	v.Relations = links
	return nil
}
func equalSet(a, b []string) bool {
	set := map[string]bool{}
	for _, name := range a {
		set[name] = true
	}
	for _, name := range b {
		if !set[name] {
			return false
		}
		delete(set, name)
	}
	return len(set) == 0
}
func SaveDatabaseSchema(ctx context.Context, id string, req CatalogEdit) error {
	c, _, err := databaseAccess(ctx, id, permission.OperationUpdate)
	if err != nil {
		return err
	}
	v, err := inspectDatabase(ctx, c, req.Refresh)
	if err != nil {
		return err
	}
	before := syncFields(v.Tables, v.Scope, v.Selected)
	if err = editCatalog(&v, req); err != nil {
		return err
	}
	if c.Source == "postgresql" && req.Scope != "all" {
		return errors.New("PostgreSQL 仅支持 public 范围")
	}
	changed := req.Refresh || v.Scope != req.Scope || !equalSet(v.Selected, req.Selected) || before != syncFields(v.Tables, req.Scope, req.Selected) || req.KBIDs != nil
	raw, err := json.Marshal(v.DatabaseCatalog)
	if err != nil {
		return err
	}
	cfg, err := common.DecryptConnectorCredentials(c.Config)
	if err != nil {
		return err
	}
	cfg["table_scope"] = req.Scope
	cfg["tables"] = req.Selected
	if c.Source == "mysql" && !v.Query && cfg["sync_mode"] != "row" {
		delete(cfg, "content_columns")
	}
	return dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"catalog_json": string(raw), "catalog_version": req.Version + 1, "config": entity.ConnectorConfig(cfg)}
		if changed {
			if err := dao.NewConnectorDAO().CancelRunningOrScheduledLogs(ctx, tx, id); err != nil {
				return err
			}
			updates["status"] = dao.SyncStatusCancel
			updates["reset_at"] = time.Now().UnixMilli()
		}
		result := tx.Model(&entity.Connector{}).Where("id = ? AND tenant_id = ? AND catalog_version = ?", id, c.TenantID, req.Version).Updates(updates)
		if result.Error != nil {
			return errors.New("结构保存失败")
		}
		if result.RowsAffected != 1 {
			return errOldCatalog
		}
		if req.KBIDs != nil {
			targets := ConnectorTargets{KBIDs: *req.KBIDs}
			return targets.apply(ctx, tx, c)
		}
		return nil
	})
}
func syncFields(tables []entity.CatalogTable, scope string, selected []string) string {
	selectedSet := make(map[string]bool, len(selected))
	for _, name := range selected {
		selectedSet[name] = true
	}
	var out strings.Builder
	for _, t := range tables {
		if t.Missing || !entity.IncludesTable(scope, selectedSet, t.Name) {
			continue
		}
		out.WriteString(t.Name)
		out.WriteByte(0)
		for _, f := range t.Fields {
			if f.Enabled {
				out.WriteByte('1')
			} else {
				out.WriteByte('0')
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func validateDBSettings(source string, cfg entity.JSONMap) error {
	if cfg == nil {
		return errors.New("请填写数据库配置")
	}
	scope, _ := entity.DatabaseSelection(cfg)
	if scope != "all" && scope != "selected" && scope != "except" {
		return errors.New("无效选表范围")
	}
	if source == "postgresql" && scope != "all" {
		return errors.New("PostgreSQL 仅支持 public 范围")
	}
	cfg["table_scope"] = scope
	return nil
}

// Capture the baseline before scheduling can expose newly discovered fields.
func initializeDatabaseCatalog(ctx context.Context, c *entity.Connector) error {
	view, err := inspectDatabase(ctx, c, true)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(view.DatabaseCatalog)
	if err != nil {
		return err
	}
	snapshot := string(raw)
	c.CatalogJSON = &snapshot
	if c.Source == "mysql" && !view.Query && c.Config["sync_mode"] != "row" {
		delete(c.Config, "content_columns")
	}
	return nil
}
