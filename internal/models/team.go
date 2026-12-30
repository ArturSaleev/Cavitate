package models

import "time"

type PackOrigin struct {
	ProjectID                                                uint `gorm:"primaryKey;autoIncrement:false"`
	Source, Version, Author, License, Category, Requirements string
	References                                               string
}
type TeamEntry struct {
	ID                uint `gorm:"primaryKey;autoIncrement"`
	ProjectID         uint `gorm:"index"`
	Agent, Kind, Text string
	CreatedAt         time.Time
}
