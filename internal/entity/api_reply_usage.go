package entity

// APIReplyUsage aggregates stateless API completions without storing messages.
type APIReplyUsage struct {
	TenantID  string `gorm:"primaryKey;size:32"`
	HourStart int64  `gorm:"primaryKey;autoIncrement:false"`
	DialogID  string `gorm:"primaryKey;size:32"`
	Replies   int64  `gorm:"not null"`
}

func (APIReplyUsage) TableName() string { return "api_reply_usage" }
