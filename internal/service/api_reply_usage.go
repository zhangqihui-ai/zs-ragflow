package service

import (
	"context"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
)

type apiChatKey struct{}

// WithAPIChat marks a native chat request authenticated by API key.
func WithAPIChat(ctx context.Context) context.Context {
	return context.WithValue(ctx, apiChatKey{}, true)
}

func successfulReply(answer string) bool {
	return strings.TrimSpace(answer) != "" && !strings.Contains(answer, "**ERROR**")
}

func countStatelessReply(ctx context.Context, tenantID, chatID string) {
	if dao.DB == nil || tenantID == "" || chatID == "" || ctx.Err() != nil {
		return
	}
	write, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := incrementAPIReplies(dao.DB.WithContext(write), tenantID, chatID, time.Now()); err != nil {
		common.Warn("Failed to record API reply", zap.Error(err))
	}
}

func incrementAPIReplies(db *gorm.DB, tenantID, chatID string, at time.Time) error {
	row := entity.APIReplyUsage{TenantID: tenantID, HourStart: at.Truncate(time.Hour).Unix(), DialogID: chatID, Replies: 1}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "hour_start"}, {Name: "dialog_id"}},
		DoUpdates: clause.Assignments(map[string]any{"replies": gorm.Expr("api_reply_usage.replies + 1")}),
	}).Create(&row).Error
}
