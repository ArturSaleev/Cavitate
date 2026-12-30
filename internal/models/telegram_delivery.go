package models

import "time"

// TelegramDelivery records stages only: never message bodies, chat/user IDs,
// bot tokens, secrets, headers or raw Telegram error responses.
type TelegramDelivery struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ProjectID    uint      `gorm:"index:telegram_delivery_owner" json:"-"`
	AgentID      string    `gorm:"index:telegram_delivery_owner" json:"-"`
	ConnectionID string    `gorm:"index:telegram_delivery_owner" json:"-"`
	Stage        string    `json:"stage"`
	HTTPStatus   int       `json:"httpStatus"`
	WorkflowID   string    `json:"workflowId,omitempty"`
	RunID        string    `json:"runId,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}
