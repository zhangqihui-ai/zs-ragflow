package entity

// PlatformEvent is an append-only record of privileged actions, without request bodies.
type PlatformEvent struct {
	ID       string `gorm:"primaryKey;size:32" json:"id"`
	Actor    string `gorm:"size:32;index" json:"actor"`
	TenantID string `gorm:"size:32;index" json:"tenant_id"`
	Action   string `gorm:"size:200" json:"action"`
	Target   string `gorm:"size:256" json:"target"`
	Reason   string `gorm:"size:512" json:"reason"`
	At       int64  `gorm:"index" json:"at"`
}

func (PlatformEvent) TableName() string { return "platform_event" }

// ManagementAccess is a short-lived, enterprise-bound browser session.
type ManagementAccess struct {
	ID       string `gorm:"size:32;primaryKey"`
	Actor    string `gorm:"size:32;index"`
	TenantID string `gorm:"size:32"`
	Expires  int64
}

func (ManagementAccess) TableName() string { return "management_access" }
