package models

type ProjectFileFolder struct {
	ID         string `gorm:"primaryKey;size:36" json:"id"`
	ProjectID  uint   `gorm:"uniqueIndex:project_file_folder_alias" json:"-"`
	Alias      string `gorm:"size:60;uniqueIndex:project_file_folder_alias" json:"alias"`
	Path       string `json:"path"`
	LSPEnabled bool   `gorm:"not null;default:false" json:"lsp_enabled"`
	CanEdit    bool   `gorm:"not null;default:false" json:"can_edit"`
	CanCreate  bool   `json:"can_create"`
}
