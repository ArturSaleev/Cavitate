package models

import "time"

type AgentRunStep struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	DurationMS  int64  `json:"durationMs"`
	Summary     string `json:"summary,omitempty"`
	ExitCode    *int   `json:"exitCode,omitempty"`
	ResultItems *int   `json:"resultItems,omitempty"`
	RunID       string `json:"run_id,omitempty"`
}

type AgentRun struct {
	ID         string         `gorm:"primaryKey;size:36" json:"run_id"`
	ProjectID  uint           `gorm:"index:agent_run_owner" json:"-"`
	AgentID    string         `gorm:"size:128;index:agent_run_owner" json:"agentId"`
	ChatID     string         `gorm:"size:128" json:"-"`
	AgentName  string         `json:"agentName"`
	Source     string         `gorm:"size:16" json:"source"`
	Status     string         `gorm:"size:16" json:"status"`
	DurationMS int64          `json:"durationMs"`
	Summary    string         `json:"summary,omitempty"`
	Steps      []AgentRunStep `gorm:"serializer:json;type:text" json:"steps"`
	CreatedAt  time.Time      `json:"createdAt"`
}
