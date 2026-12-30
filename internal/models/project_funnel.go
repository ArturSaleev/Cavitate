package models

// ProjectFunnel is installation-local network configuration; never export it.
type ProjectFunnel struct {
	ProjectID uint   `gorm:"primaryKey;autoIncrement:false"`
	ID        string `gorm:"size:36;uniqueIndex;not null"`
	Enabled   bool
	AutoStart bool
	URL       string
	Target    string
	Status    string
}
