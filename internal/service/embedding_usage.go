package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/entity/models"
	"ragflow/internal/permission"
)

func workspaceEmbeddingModel(ctx context.Context, target *modelTarget) *models.EmbeddingModel {
	model := models.NewEmbeddingModelWithInfo(target.Driver, &target.ModelName, target.APIConfig, inputTokenLimit(target), modelInfoFromTarget(target))
	tenant := permission.TenantIDFromContext(ctx)
	if tenant == "" {
		return model
	}
	name, provider := target.ModelName, target.ProviderName
	model.RecordUsage = func(call context.Context, tokens int, estimated bool) {
		if dao.DB == nil {
			return
		}
		write, cancel := context.WithTimeout(context.WithoutCancel(call), time.Second)
		defer cancel()
		if err := recordEmbeddingUsage(dao.DB.WithContext(write), tenant, name, provider, time.Now(), tokens, estimated); err != nil {
			common.Warn(fmt.Sprintf("Failed to record embedding usage: %v", err))
		}
	}
	return model
}

func recordEmbeddingUsage(db *gorm.DB, tenant, name, provider string, at time.Time, tokens int, estimated bool) error {
	row := entity.EmbeddingUsage{TenantID: tenant, HourStart: at.Truncate(time.Hour).Unix(), ModelKey: fmt.Sprintf("%x", sha256.Sum256([]byte(provider+"\x00"+name))), Model: name, Provider: provider, Tokens: int64(tokens), Calls: 1}
	if estimated {
		row.Estimated = row.Tokens
	}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "hour_start"}, {Name: "model_key"}},
		DoUpdates: clause.Assignments(map[string]any{
			"tokens":    gorm.Expr("embedding_usage.tokens + ?", row.Tokens),
			"estimated": gorm.Expr("embedding_usage.estimated + ?", row.Estimated),
			"calls":     gorm.Expr("embedding_usage.calls + 1"),
		}),
	}).Create(&row).Error
}

func (r *DashboardResponse) addEmbeddingUsage(db *gorm.DB, tenant string, start, dailyStart, now time.Time, step time.Duration) error {
	var older int64
	if err := db.Model(&entity.EmbeddingUsage{}).Where("tenant_id = ? AND hour_start < ?", tenant, dailyStart.Unix()).Select("COALESCE(SUM(tokens),0)").Scan(&older).Error; err != nil {
		return err
	}
	r.TotalTokens += older
	r.InputTokens += older
	var rows []entity.EmbeddingUsage
	if err := db.Where("tenant_id = ? AND hour_start BETWEEN ? AND ?", tenant, dailyStart.Unix(), now.Unix()).Find(&rows).Error; err != nil {
		return err
	}
	byModel := map[string]*modelSeries{}
	for _, row := range rows {
		at := time.Unix(row.HourStart, 0)
		r.TotalTokens += row.Tokens
		r.InputTokens += row.Tokens
		day := int(at.Sub(dailyStart) / (24 * time.Hour))
		if day < len(r.Daily) {
			r.Daily[day].Input += row.Tokens
			r.Daily[day].Total += row.Tokens
		}
		if at.Before(start) {
			continue
		}
		i := int(at.Sub(start) / step)
		if i >= len(r.Trend) {
			continue
		}
		p := &r.Trend[i]
		if p.Embedding == nil {
			p.Embedding = new(int64)
		}
		*p.Embedding += row.Calls
		p.Input += row.Tokens
		p.Total += row.Tokens
		r.PeriodTokens += row.Tokens
		m := byModel[row.ModelKey]
		if m == nil {
			m = &modelSeries{Kind: "embedding", Model: row.Model, Provider: row.Provider, Daily: make([]tokenBucket, len(r.Trend))}
			byModel[row.ModelKey] = m
			r.ModelUsage = append(r.ModelUsage, m)
		}
		m.Estimated += row.Estimated
		m.Daily[i].Calls += row.Calls
		m.Daily[i].Input += row.Tokens
		m.Daily[i].Total += row.Tokens
	}
	return nil
}
