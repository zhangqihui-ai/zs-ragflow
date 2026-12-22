package handler

import (
	"encoding/base64"
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service"
	"strings"
	"time"
)

const managementCookie = "zs_management"

func platformActor(c *gin.Context) *entity.User {
	u, _, _ := GetUser(c)
	if c.GetBool("auth_via_api_token") || u == nil || u.IsSuperuser == nil || !*u.IsSuperuser {
		common.RespondError(c, common.CodeForbidden, "仅平台管理员可访问")
		return nil
	}
	return u
}

func platformEvent(db *gorm.DB, actor, tenant, action, target, reason string) error {
	return db.Create(&entity.PlatformEvent{ID: common.GenerateToken(), Actor: actor, TenantID: tenant, Action: action, Target: target, Reason: reason, At: time.Now().UnixMilli()}).Error
}

func closeManagement(c *gin.Context, actor string) error {
	id, err := c.Cookie(managementCookie)
	if err != nil || id == "" {
		return nil
	}
	c.SetCookie(managementCookie, "", -1, "/", "", c.Request.TLS != nil, true)
	return dao.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var a entity.ManagementAccess
		err := tx.Where("id=? AND actor=?", id, actor).Take(&a).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := tx.Delete(&a).Error; err != nil {
			return err
		}
		return platformEvent(tx, actor, a.TenantID, "管理访问结束", "", "")
	})
}

func resolveManagement(c *gin.Context, identity *service.AuthIdentity) bool {
	id, err := c.Cookie(managementCookie)
	if err != nil || id == "" {
		return true
	}
	actor := identity.User.ID
	ctx := c.Request.Context()
	db := dao.DB.WithContext(ctx)
	var a entity.ManagementAccess
	err = db.Where("id=? AND actor=?", id, actor).Take(&a).Error
	if err == nil && a.Expires > time.Now().UnixMilli() {
		_, err = dao.NewTenantDAO().GetByID(ctx, db, a.TenantID)
		if err == nil {
			if c.FullPath() == "/api/v1/auth/logout" {
				err = closeManagement(c, actor)
			} else {
				err = platformEvent(db, actor, a.TenantID, c.Request.Method+" "+c.FullPath(), c.Param("dataset_id")+c.Param("document_id")+c.Param("user_id"), "")
			}
			if err == nil {
				c.Set("management_until", a.Expires)
				identity.TenantID = a.TenantID
				identity.WorkspaceTeamID = a.TenantID
				identity.WorkspaceRole = permission.RoleOwner
				c.Request = c.Request.WithContext(permission.WithManagementAccess(ctx, actor, a.TenantID))
				return true
			}
		}
	}
	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		if closeManagement(c, actor) == nil && (c.FullPath() == "/api/v1/users/me/workspace-teams" || c.FullPath() == "/api/v1/auth/logout" || strings.HasPrefix(c.FullPath(), "/api/v1/platform/")) {
			return true
		}
	}
	common.RespondError(c, common.CodeForbidden, "管理访问已结束，请刷新页面")
	c.Abort()
	return false
}

func PlatformOverview(c *gin.Context) {
	if platformActor(c) == nil {
		return
	}
	db := dao.DB.WithContext(c.Request.Context())
	users := []map[string]any{}
	teams := []map[string]any{}
	events := []entity.PlatformEvent{}
	members := []map[string]any{}
	departments := []map[string]any{}
	queries := []*gorm.DB{
		db.Model(&entity.User{}).Select("id,email,nickname,is_active,is_superuser,create_time").Where("status=?", "1").Order("create_time DESC").Find(&users),
		db.Model(&entity.Tenant{}).Select("id,name,description,status,storage_quota_bytes,create_time").Where("workspace_type=?", entity.WorkspaceEnterprise).Order("name").Find(&teams),
		db.Model(&entity.UserTenant{}).Select("tenant_id,user_id,role").Where("status=?", entity.TenantMembershipStatusJoined).Find(&members),
		db.Model(&entity.WorkspaceDepartment{}).Select("id,name,tenant_id").Order("name").Find(&departments),
		db.Order("at DESC").Limit(200).Find(&events),
	}
	for _, q := range queries {
		if q.Error != nil {
			respondWorkspace(c, nil, q.Error)
			return
		}
	}
	var ids []string
	for _, t := range teams {
		if id, ok := t["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	usage, err := dao.ListWorkspaceStorage(c.Request.Context(), db, ids)
	respondWorkspace(c, gin.H{"users": users, "teams": teams, "members": members, "departments": departments, "events": events, "usage": usage}, err)
}

type platformInput struct {
	ID, Email, Name, Password, Reason, Tenant, Role, Owner string
	Departments                                            []string
	Quota                                                  int64
}

func PlatformAction(c *gin.Context) {
	actor, _, _ := GetUser(c)
	action := c.Param("action")
	if action != "password" {
		actor = platformActor(c)
		if actor == nil {
			return
		}
	}
	if actor == nil || (action == "password" && !actor.MustChangePassword) || c.GetBool("auth_via_api_token") {
		common.RespondError(c, common.CodeForbidden, "仅限登录用户")
		return
	}
	var input platformInput
	if c.ShouldBindJSON(&input) != nil {
		common.RespondError(c, common.CodeBadRequest, "请检查输入")
		return
	}
	ctx := c.Request.Context()
	db := dao.DB.WithContext(ctx)
	input.Name = strings.TrimSpace(input.Name)
	input.Email = strings.TrimSpace(input.Email)
	input.Reason = strings.TrimSpace(input.Reason)
	if len([]rune(input.Reason)) > 512 || len([]rune(input.Name)) > 100 {
		common.RespondError(c, common.CodeBadRequest, "输入内容过长")
		return
	}
	var hash string
	if action == "create-user" || action == "reset" || action == "password" {
		plain, err := common.DecryptPassword(input.Password)
		decoded, decodeErr := base64.StdEncoding.DecodeString(plain)
		if err != nil || decodeErr != nil || len(decoded) < 8 || (action == "password" && actor.Password != nil && common.CheckWerkzeugPassword(plain, *actor.Password)) {
			common.RespondError(c, common.CodeBadRequest, "请设置至少 8 位且与原密码不同的新密码")
			return
		}
		hash, err = common.GenerateWerkzeugPasswordHash(plain)
		if err != nil {
			respondWorkspace(c, nil, err)
			return
		}
	}
	switch action {
	case "enter":
		if input.Reason == "" {
			common.RespondError(c, common.CodeBadRequest, "请填写管理访问原因")
			return
		}
		t, err := dao.NewTenantDAO().GetByID(ctx, db, input.Tenant)
		if err != nil || t.WorkspaceType != entity.WorkspaceEnterprise {
			respondWorkspace(c, nil, permission.ErrResourceNotFound)
			return
		}
		if err = closeManagement(c, actor.ID); err != nil {
			respondWorkspace(c, nil, err)
			return
		}
		a := entity.ManagementAccess{ID: common.GenerateToken(), Actor: actor.ID, TenantID: t.ID, Expires: time.Now().Add(30 * time.Minute).UnixMilli()}
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := platformEvent(tx, actor.ID, t.ID, "管理访问开启", "", input.Reason); err != nil {
				return err
			}
			return tx.Create(&a).Error
		})
		if err == nil {
			c.SetSameSite(http.SameSiteStrictMode)
			c.SetCookie(managementCookie, a.ID, 1800, "/", "", c.Request.TLS != nil, true)
		}
		respondWorkspace(c, nil, err)
		return
	case "exit":
		respondWorkspace(c, nil, closeManagement(c, actor.ID))
		return
	case "create-enterprise":
		var owner entity.User
		if err := db.Where("id=? AND status=? AND is_active=?", input.Owner, "1", "1").Take(&owner).Error; err != nil || (owner.IsSuperuser != nil && *owner.IsSuperuser) {
			respondWorkspace(c, nil, permission.ErrResourceNotFound)
			return
		}
		team, err := service.NewTenantService().CreateWorkspace(permission.WithIdentity(ctx, owner.ID, ""), input.Name, input.Reason)
		if err == nil {
			err = platformEvent(db, actor.ID, team.ID, action, owner.ID, "")
		}
		respondWorkspace(c, team, err)
		return
	case "assign", "quota", "archive":
		managed := permission.WithManagementAccess(permission.WithIdentity(ctx, actor.ID, input.Tenant), actor.ID, input.Tenant)
		svc := service.NewTenantService()
		var err error
		switch action {
		case "assign":
			_, _, err = svc.AddMember(managed, input.Tenant, &service.AddMemberRequest{Email: input.Email, Role: input.Role, DepartmentIDs: input.Departments})
		case "quota":
			err = svc.SetWorkspaceStorageQuota(managed, input.Tenant, input.Quota)
		case "archive":
			err = svc.ArchiveWorkspace(managed, input.Tenant)
		}
		if err == nil {
			err = platformEvent(db, actor.ID, input.Tenant, action, input.Email, "")
		}
		respondWorkspace(c, nil, err)
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if action == "password" {
			input.ID = actor.ID
		}
		if action == "restore" {
			result := tx.Model(&entity.Tenant{}).Where("id=? AND workspace_type=? AND status=?", input.Tenant, entity.WorkspaceEnterprise, entity.StatusInvalid).Update("status", entity.StatusValid)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return permission.ErrResourceNotFound
			}
			return platformEvent(tx, actor.ID, input.Tenant, action, "", "")
		}
		if action == "create-user" {
			if input.Name == "" || !strings.Contains(input.Email, "@") || len(input.Email) > 254 {
				return common.NewCodedError(common.CodeBadRequest, "请输入正确的姓名和邮箱")
			}
			var n int64
			if err := tx.Model(&entity.User{}).Where("lower(email)=?", strings.ToLower(input.Email)).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return common.NewCodedError(common.CodeConflict, "该账号已存在")
			}
			status, token, channel := "1", common.GenerateToken(), "password"
			input.ID = common.GenerateToken()
			u := entity.User{ID: input.ID, Email: input.Email, Nickname: input.Name, Password: &hash, AccessToken: &token, Status: &status, IsActive: "1", IsAuthenticated: "1", IsAnonymous: "0", LoginChannel: &channel, MustChangePassword: true}
			if err := tx.Create(&u).Error; err != nil {
				return err
			}
			if input.Tenant != "" {
				if err := service.AddNewEnterpriseAccount(ctx, tx, input.Tenant, u.ID, input.Role, input.Departments); err != nil {
					return err
				}
			}
			return platformEvent(tx, actor.ID, input.Tenant, action, input.ID, "")
		}
		var user entity.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status=?", input.ID, "1").Take(&user).Error; err != nil {
			return err
		}
		if user.IsSuperuser != nil && *user.IsSuperuser && action != "password" {
			return permission.ErrPermissionDenied
		}
		updates := map[string]any{}
		switch action {
		case "rename":
			if input.Name == "" {
				return permission.ErrInvalidPermission
			}
			updates["nickname"] = input.Name
		case "disable":
			updates["is_active"] = "0"
		case "enable":
			updates["is_active"] = "1"
		case "reset", "password":
			updates["password"] = hash
			updates["must_change_password"] = action == "reset"
		default:
			return permission.ErrInvalidPermission
		}
		if action == "disable" || action == "reset" || action == "password" {
			updates["access_token"] = common.GenerateToken()
			if err := tx.Where("user_id=?", user.ID).Delete(&entity.APIToken{}).Error; err != nil {
				return err
			}
			if err := tx.Where("actor=?", user.ID).Delete(&entity.ManagementAccess{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&user).Updates(updates).Error; err != nil {
			return err
		}
		return platformEvent(tx, actor.ID, "", action, user.ID, "")
	})
	respondWorkspace(c, nil, err)
}
