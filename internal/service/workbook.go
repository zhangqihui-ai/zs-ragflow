package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/storage"
	"ragflow/internal/utility"
	"strings"
)

type BookRequest struct {
	Revision                             int64
	Action, Name, Sheet, Word, Signature string
	Page                                 int
	Header                               int
	Fields                               []SheetField
	Label, Note                          string
	Confirm                              bool
}
type BookView struct {
	entity.Workbook
	BookVersion
	Undo     bool
	ReadOnly bool
	Links    map[string]string
}
type WorkbookUpload struct {
	Name string
	Data []byte
}

var staleBook = errors.New("版本已变化，请刷新后重新操作")

func bookAccess(ctx context.Context) (string, string, bool, error) {
	tenant, err := requireCurrentTenantID(ctx)
	user := permission.UserIDFromContext(ctx)
	if err != nil || user == "" {
		return "", "", false, permission.ErrPermissionDenied
	}
	role, err := permission.WorkspaceRole(ctx, dao.DB, user, tenant)
	return tenant, user, role == permission.RoleViewer, err
}
func loadBook(ctx context.Context, id string) (BookView, error) {
	var b BookView
	tenant, user, viewer, err := bookAccess(ctx)
	if err != nil {
		return b, err
	}
	if err = dao.DB.WithContext(ctx).Where("id=? AND tenant_id=?", id, tenant).Take(&b.Workbook).Error; err != nil {
		return b, permission.ErrResourceNotFound
	}
	if err = permission.NewDatabaseChecker(dao.DB).CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindFile, ID: id}, permission.OperationRead); err != nil {
		return b, err
	}
	b.ReadOnly = viewer || b.Owner != user
	b.Undo = b.Previous != ""
	if err = json.Unmarshal([]byte(b.Current), &b.BookVersion); err != nil {
		return b, err
	}
	b.Links = map[string]string{}
	if !b.ReadOnly {
		var links []struct{ ID, Name string }
		err = dao.DB.WithContext(ctx).Table("file2document f").Select("k.id,k.name").Joins("JOIN document d ON d.id=f.document_id JOIN knowledgebase k ON d.kb_id=k.id").Where("f.file_id=? AND k.tenant_id=?", id, tenant).Scan(&links).Error
		for _, l := range links {
			b.Links[l.ID] = l.Name
		}
	} else {
		for i := range b.Sheets {
			for j := range b.Sheets[i].Fields {
				b.Sheets[i].Fields[j].Examples = nil
			}
		}
	}
	return b, err
}
func ListBooks(ctx context.Context) (any, error) {
	tenant, _, _, err := bookAccess(ctx)
	if err != nil {
		return nil, err
	}
	var books []entity.Workbook
	if err = dao.DB.WithContext(ctx).Where("tenant_id=?", tenant).Order("name,id").Find(&books).Error; err != nil {
		return nil, err
	}
	out := []any{}
	for _, b := range books {
		if permission.NewDatabaseChecker(dao.DB).CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindFile, ID: b.ID}, permission.OperationRead) != nil {
			continue
		}
		var v BookVersion
		if err = json.Unmarshal([]byte(b.Current), &v); err != nil {
			return nil, err
		}
		rows := 0
		for _, s := range v.Sheets {
			rows += s.Rows
		}
		out = append(out, map[string]any{"id": b.ID, "name": b.Name, "count": len(v.Sheets), "rows": rows, "number": v.Number})
	}
	return out, nil
}
func (b *BookView) persist(ctx context.Context, create bool, size int64) error {
	raw, err := json.Marshal(b.BookVersion)
	if err != nil {
		return err
	}
	b.Current = string(raw)
	db := dao.DB.WithContext(ctx)
	return db.Transaction(func(tx *gorm.DB) error {
		if create {
			b.Revision = 1
			if err := tx.Create(&b.Workbook).Error; err != nil {
				return err
			}
			file := entity.File{ID: b.ID, ParentID: b.ID[:26] + "-books", TenantID: b.TenantID, UserID: b.Owner, CreatedBy: b.Owner, Name: b.Filename, Type: string(utility.FilenameType(b.Filename)), SourceType: entity.WorkbookSource, Location: &b.Key, Size: size}
			if err := tx.Create(&file).Error; err != nil {
				return err
			}
			return permission.NewDatabaseChecker(tx).GrantResourceOwner(ctx, permission.ResourceRef{Kind: permission.ResourceKindFile, ID: b.ID})
		}
		result := tx.Model(&entity.Workbook{}).Where("id=? AND tenant_id=? AND revision=?", b.ID, b.TenantID, b.Revision).Updates(map[string]any{"current": b.Current, "previous": b.Previous, "revision": b.Revision + 1, "name": b.Name})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return staleBook
		}
		if size >= 0 {
			return tx.Model(&entity.File{}).Where("id=? AND tenant_id=?", b.ID, b.TenantID).Updates(map[string]any{"location": b.Key, "size": size, "name": b.Filename, "type": string(utility.FilenameType(b.Filename))}).Error
		}
		return nil
	})
}
func buildVersion(ctx context.Context, u WorkbookUpload, old BookVersion) (BookVersion, []string, error) {
	sheets, err := parseSheets(ctx, u.Name, u.Data)
	v := BookVersion{Filename: u.Name, Number: old.Number + 1}
	if err != nil {
		return v, nil, err
	}
	diff := []string{}
	before := map[string]*Sheet{}
	for i, s := range old.Sheets {
		before[s.Name] = &old.Sheets[i]
	}
	for _, data := range sheets {
		prev := before[data.Name]
		delete(before, data.Name)
		header := -1
		if prev != nil {
			header = prev.Header
		}
		t, changes, err := data.schema(header, prev, true)
		if err != nil && prev != nil {
			diff = append(diff, "冲突 · "+data.Name+" 原表头行失效，请核对自动识别结果")
			t, changes, err = data.schema(-1, prev, true)
		}
		if err != nil {
			return v, nil, err
		}
		if prev == nil {
			diff = append(diff, fmt.Sprintf("新增表 %s · %d 行 %d 列", t.Name, t.Rows, t.Width))
		} else {
			for _, x := range changes {
				diff = append(diff, t.Name+" · "+x)
			}
		}
		v.Sheets = append(v.Sheets, t)
	}
	for _, s := range old.Sheets {
		if before[s.Name] != nil {
			diff = append(diff, "移除表 "+s.Name)
		}
	}
	return v, diff, nil
}
func Workbooks(ctx context.Context, id string, r BookRequest, u WorkbookUpload) (any, error) {
	tenant, user, viewer, err := bookAccess(ctx)
	if err != nil {
		return nil, err
	}
	var b BookView
	create := id == ""
	if create {
		if viewer || r.Action != "create" {
			return nil, permission.ErrPermissionDenied
		}
		if err = permission.NewDatabaseChecker(dao.DB).CheckFeature(ctx, "file", permission.ActionWrite); err != nil {
			return nil, err
		}
		b.Workbook = entity.Workbook{ID: common.GenerateToken(), Name: u.Name, TenantID: tenant, Owner: user}
	} else {
		b, err = loadBook(ctx, id)
		if err != nil {
			return nil, err
		}
		if r.Action == "" {
			return b, nil
		}
		if b.ReadOnly {
			return nil, permission.ErrPermissionDenied
		}
		if r.Revision != b.Revision {
			return nil, staleBook
		}
	}
	store := storage.GetStorageFactory().GetStorage()
	bucket := b.ID[:26] + "-books"
	var prev BookVersion
	if b.Previous != "" {
		if err = json.Unmarshal([]byte(b.Previous), &prev); err != nil {
			return nil, err
		}
	}
	switch r.Action {
	case "create", "preview", "activate":
		if err = common.ValidateNameRunes(u.Name, common.NameLimit255); err != nil {
			return nil, err
		}
		v, diff, err := buildVersion(ctx, u, b.BookVersion)
		if err != nil {
			return nil, err
		}
		sig := Hash128(string(u.Data) + u.Name)
		if r.Action == "preview" {
			return map[string]any{"changes": diff, "signature": sig}, nil
		}
		if !create && (r.Action != "activate" || r.Signature != sig || !r.Confirm) {
			return nil, staleBook
		}
		v.Key = common.GenerateToken()
		if err = store.Put(ctx, bucket, v.Key, u.Data); err != nil {
			return nil, err
		}
		b.Previous = b.Current
		b.BookVersion = v
		if err = b.persist(ctx, create, int64(len(u.Data))); err != nil {
			_ = store.Remove(context.WithoutCancel(ctx), bucket, v.Key)
			return nil, err
		}
		if prev.Key != "" {
			_ = store.Remove(context.WithoutCancel(ctx), bucket, prev.Key)
		}
		return map[string]string{"id": b.ID}, nil
	case "undo":
		if prev.Key == "" || !r.Confirm {
			return nil, staleBook
		}
		data, err := store.Get(ctx, bucket, prev.Key)
		if err != nil {
			return nil, err
		}
		discard := b.Key
		b.BookVersion = prev
		b.Previous = ""
		if err = b.persist(ctx, false, int64(len(data))); err != nil {
			return nil, err
		}
		_ = store.Remove(context.WithoutCancel(ctx), bucket, discard)
		return true, nil
	case "delete":
		if len(b.Links) > 0 {
			return nil, errors.New("请先解除知识库关联")
		}
		err = dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Where("id=? AND tenant_id=? AND revision=?", id, tenant, b.Revision).Delete(&entity.Workbook{})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return staleBook
			}
			return tx.Where("id=? AND tenant_id=?", id, tenant).Delete(&entity.File{}).Error
		})
		if err == nil {
			for _, key := range []string{b.Key, prev.Key} {
				if key != "" {
					_ = store.Remove(context.WithoutCancel(ctx), bucket, key)
				}
			}
		}
		return true, err
	case "rename":
		b.Name = strings.TrimSpace(r.Name)
		if err = common.ValidateNameRunes(b.Name, common.NameLimit255); err != nil {
			return nil, err
		}
		return true, b.persist(ctx, false, -1)
	case "rows", "settings":
		data, err := store.Get(ctx, bucket, b.Key)
		if err != nil {
			return nil, err
		}
		sheets, err := parseSheets(ctx, b.Filename, data)
		if err != nil {
			return nil, err
		}
		for i, s := range sheets {
			if s.Name != r.Sheet {
				continue
			}
			t := b.Sheets[i]
			if r.Action == "rows" {
				var result = []SheetRow{}
				total := 0
				for _, row := range s.Rows {
					if !r.Confirm && row.Line <= t.Header {
						continue
					}
					if r.Word != "" && !strings.Contains(strings.ToLower(strings.Join(row.Values, " ")), strings.ToLower(r.Word)) {
						continue
					}
					if total/20 == max(0, r.Page-1) {
						result = append(result, row)
					}
					total++
				}
				return map[string]any{"rows": result, "total": total}, nil
			}
			if len(r.Fields) != len(t.Fields) || r.Header < 0 {
				return nil, staleBook
			}
			t.Note, t.Label = r.Note, r.Label
			for j, f := range r.Fields {
				switch f.Type {
				case "自动", "文本", "整数", "小数", "日期", "日期时间", "布尔值":
				default:
					return nil, errors.New("字段类型无效")
				}
				target := &t.Fields[j]
				target.Type, target.Label, target.Note, target.Enabled = f.Type, f.Label, f.Note, f.Enabled
			}
			updated, _, err := s.schema(r.Header, &t, false)
			if err != nil {
				return nil, err
			}
			b.Sheets[i] = updated
			return true, b.persist(ctx, false, -1)
		}
	}
	return nil, errors.New("工作表或操作无效")
}
