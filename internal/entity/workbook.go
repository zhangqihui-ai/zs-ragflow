package entity

// Workbook holds versioned column settings. Original bytes live in object storage.
type Workbook struct {
	ID       string `gorm:"primaryKey;size:32" json:"id"`
	TenantID string `gorm:"size:32;index" json:"-"`
	Owner    string `gorm:"size:32" json:"-"`
	Name     string `gorm:"size:255" json:"name"`
	Revision int64  `json:"revision"`
	Current  string `gorm:"type:longtext" json:"-"`
	Previous string `gorm:"type:longtext" json:"-"`
}

const WorkbookSource = "workbook"

// UsesFileStorage reports whether linked documents read the original file object.
func (f File) UsesFileStorage() bool {
	return FileSource(f.SourceType) == FileSourceLocal || f.SourceType == WorkbookSource
}
