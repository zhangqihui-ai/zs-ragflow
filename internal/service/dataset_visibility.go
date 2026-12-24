package service

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

// SetDatasetVisibility replaces all dataset grants inside the caller's workspace transaction.
func SetDatasetVisibility(ctx context.Context, tx *gorm.DB, kb *entity.Knowledgebase, visibility string, ids []string) error {
	actor := permission.UserIDFromContext(ctx)
	if actor == "" || kb.TenantID != permission.TenantIDFromContext(ctx) || kb.CreatedBy == "" {
		return permission.ErrPermissionDenied
	}
	ids = common.Deduplicate(ids)
	if (visibility == "department") != (len(ids) > 0) {
		return errors.New("部门共享必须指定所属部门，其他范围不能指定部门")
	}
	grants := []entity.ResourceGrant{}
	add := func(kind, id string, mask int32) {
		grants = append(grants, entity.ResourceGrant{ID: common.GenerateToken(), TenantID: kb.TenantID, ResourceKind: string(permission.ResourceKindDataset), ResourceID: kb.ID, SubjectType: kind, SubjectID: id, PermissionMask: mask, GrantedBy: actor})
	}
	add(entity.GrantSubjectUser, kb.CreatedBy, permission.ResourcePermissionOwner)
	switch visibility {
	case "me":
	case "team":
		add(entity.GrantSubjectTenant, kb.TenantID, permission.ResourcePermissionWrite)
	case "department":
		var allowed []string
		if err := tx.Table("workspace_department d").Select("DISTINCT target.id").
			Joins("JOIN workspace_department target ON target.tenant_id=d.tenant_id AND (target.id=d.id OR target.id=d.parent_id)").
			Joins("JOIN user_tenant m ON m.tenant_id=d.tenant_id AND m.user_id=? AND m.status=?", actor, entity.TenantMembershipStatusJoined).
			Joins("LEFT JOIN workspace_department_member l ON l.tenant_id=m.tenant_id AND l.user_id=m.user_id AND l.department_id=d.id").
			Where("d.tenant_id=? AND target.id IN ? AND (d.id=m.workspace_department_id OR l.id IS NOT NULL)", kb.TenantID, ids).Pluck("target.id", &allowed).Error; err != nil {
			return err
		}
		if len(allowed) != len(ids) {
			return permission.ErrPermissionDenied
		}
		for _, id := range allowed {
			add(entity.GrantSubjectDepartment, id, permission.ResourcePermissionWrite)
		}
	default:
		return errors.New("无效的可见范围")
	}
	if err := tx.Where("tenant_id=? AND resource_kind=? AND resource_id=?", kb.TenantID, permission.ResourceKindDataset, kb.ID).Delete(&entity.ResourceGrant{}).Error; err != nil {
		return err
	}
	if err := tx.Create(&grants).Error; err != nil {
		return err
	}
	return recordTenantPermissionChange(ctx, tx, kb.TenantID, "resource.visibility.updated", "user", actor, "dataset", kb.ID, "update", 0, 0, kb.Permission, map[string]any{"permission": visibility, "department_ids": ids})
}
