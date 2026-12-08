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

package dao

import (
	"context"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

func backfillPersonalWorkspaces(ctx context.Context, db *gorm.DB) error {
	const kingdomSuffix = "'s Kingdom"
	const workspaceSuffix = " 工作空间"

	owners := db.WithContext(ctx).Model(&entity.UserTenant{}).Select("tenant_id").
		Where("tenant_id = user_id AND role = ? AND status = ?", "owner", entity.TenantMembershipStatusJoined)
	var workspaces []entity.Tenant
	return db.WithContext(ctx).Where("id IN (?)", owners).
		Where("(workspace_type = ? OR (workspace_type = ? AND (name IS NULL OR name = ? OR name LIKE ? OR name LIKE ?)))",
			"", entity.WorkspacePersonal, "", "%"+kingdomSuffix, "%"+workspaceSuffix).
		FindInBatches(&workspaces, 200, func(tx *gorm.DB, _ int) error {
			ids := make([]string, 0, len(workspaces))
			for _, workspace := range workspaces {
				ids = append(ids, workspace.ID)
			}
			var users []entity.User
			if err := tx.Select("id", "nickname", "email").Where("id IN ?", ids).Find(&users).Error; err != nil {
				return err
			}
			usersByID := make(map[string]entity.User, len(users))
			for _, user := range users {
				usersByID[user.ID] = user
			}

			for _, workspace := range workspaces {
				user, found := usersByID[workspace.ID]
				if !found {
					continue
				}
				updates := make(map[string]interface{})
				if workspace.WorkspaceType == "" {
					updates["workspace_type"] = entity.WorkspacePersonal
				}

				name := ""
				if workspace.Name != nil {
					name = *workspace.Name
				}
				username, legacyName := strings.CutSuffix(name, kingdomSuffix)
				if !legacyName {
					username, legacyName = strings.CutSuffix(name, workspaceSuffix)
				}
				if legacyName || name == "" {
					if strings.TrimSpace(username) == "" {
						username = user.Nickname
					}
					if strings.TrimSpace(username) == "" {
						username = strings.SplitN(user.Email, "@", 2)[0]
					}
					updates["name"] = common.PersonalWorkspaceName(username)
				}
				if len(updates) == 0 {
					continue
				}
				if err := tx.Model(&entity.Tenant{}).Where("id = ? AND workspace_type = ?", workspace.ID, workspace.WorkspaceType).
					Updates(updates).Error; err != nil {
					return err
				}
			}
			return nil
		}).Error
}
