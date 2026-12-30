package models

import "time"

type AgentWorkflow struct {
	ID         string    `gorm:"primaryKey;size:36" json:"id"`
	ProjectID  uint      `gorm:"index:workflow_owner" json:"-"`
	AgentID    string    `gorm:"size:128;index:workflow_owner" json:"-"`
	Definition string    `gorm:"type:text;not null" json:"-"`
	Version    uint64    `json:"version"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type AgentWorkflowRun struct {
	ID         string    `gorm:"primaryKey;size:36" json:"id"`
	WorkflowID string    `gorm:"size:36;index" json:"workflowId"`
	ProjectID  uint      `gorm:"index:workflow_run_owner" json:"-"`
	AgentID    string    `gorm:"size:128;index:workflow_run_owner" json:"-"`
	Status     string    `gorm:"size:16" json:"status"`
	Input      string    `gorm:"type:text" json:"input"`
	Output     string    `gorm:"type:text" json:"output"`
	Steps      string    `gorm:"type:text" json:"steps"`
	Error      string    `gorm:"type:text" json:"error,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// WorkflowPluginInstallation records an installed catalog entry.
type WorkflowPluginInstallation struct {
	ID string `gorm:"primaryKey;size:64" json:"id"`
}

// WorkflowPluginConnection owns settings for one agent or a reusable preset.
type WorkflowPluginConnection struct {
	ID          string `gorm:"primaryKey;size:36" json:"id"`
	ProjectID   uint   `gorm:"index:plugin_owner" json:"-"`
	AgentID     string `gorm:"index:plugin_owner;size:128" json:"-"`
	Plugin      string `gorm:"size:64" json:"plugin"`
	Name        string `gorm:"size:128" json:"name"`
	Credentials string `gorm:"type:text" json:"-"`
}
