package entity

// EmbeddingUsage stores hourly totals without retaining any input text.
type EmbeddingUsage struct {
	TenantID  string `gorm:"primaryKey;size:32"`
	HourStart int64  `gorm:"primaryKey;autoIncrement:false"`
	ModelKey  string `gorm:"primaryKey;size:64"`
	Model     string `gorm:"size:512;not null"`
	Provider  string `gorm:"size:256;not null"`
	Tokens    int64  `gorm:"not null"`
	Estimated int64  `gorm:"not null"`
	Calls     int64  `gorm:"not null"`
}

func (EmbeddingUsage) TableName() string { return "embedding_usage" }
