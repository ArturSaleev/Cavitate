package models

import "time"

type AgentDelegation struct {
	OriginChatID string    `gorm:"size:128" json:"originChatId,omitempty"`
	Background   bool      `gorm:"not null;default:false;index" json:"background"`
	RunID        string    `json:"run_id,omitempty"`
	ID           string    `gorm:"primaryKey;size:36" json:"id"`
	ProjectID    uint      `gorm:"index:delegation_owner" json:"-"`
	AgentID      string    `gorm:"size:128;index:delegation_owner" json:"agentId"`
	TargetID     string    `gorm:"size:128" json:"targetId"`
	TargetName   string    `json:"targetName"`
	Task         string    `gorm:"type:text" json:"task"`
	Result       string    `gorm:"type:text" json:"result,omitempty"`
	Error        string    `gorm:"type:text" json:"error,omitempty"`
	Status       string    `gorm:"size:16" json:"status"`
	CreatedAt    time.Time `json:"createdAt"`
}
