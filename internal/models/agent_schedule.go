package models

import "time"

type AgentSchedule struct {
	ID           string     `gorm:"primaryKey;size:36" json:"id"`
	ProjectID    uint       `gorm:"index:agent_schedule_owner" json:"-"`
	AgentID      string     `gorm:"index:agent_schedule_owner" json:"-"`
	Prompt       string     `json:"prompt"`
	TimeZone     string     `json:"time_zone"`
	OnceAt       string     `json:"once_at"`
	Cron         string     `json:"cron"`
	Enabled      bool       `json:"enabled"`
	NextRun      *time.Time `gorm:"index:agent_schedule_due" json:"next_run"`
	LastRun      *time.Time `json:"last_run"`
	Status       string     `json:"status"`
	Continuation bool       `gorm:"not null;default:false" json:"-"`
	Revision     uint64     `gorm:"not null;default:0" json:"-"`
	RunID        string     `json:"run_id,omitempty"`
}
