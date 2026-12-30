package models

import "time"

type AgentMemory struct {
	ID        string    `gorm:"primaryKey;size:36" json:"id"`
	ProjectID uint      `gorm:"uniqueIndex:agent_memory_topic" json:"-"`
	AgentID   string    `gorm:"size:128;uniqueIndex:agent_memory_topic" json:"-"`
	Status    string    `gorm:"size:12;uniqueIndex:agent_memory_topic" json:"status"`
	TopicKey  string    `gorm:"size:64;uniqueIndex:agent_memory_topic" json:"-"`
	Topic     string    `json:"topic"`
	Text      string    `gorm:"type:text" json:"text"`
	UpdatedAt time.Time `json:"updatedAt"`
}
