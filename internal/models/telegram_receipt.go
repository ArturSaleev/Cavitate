package models

import "time"

// TelegramReceipt is a delivery deduplication/outbox record, not a diagnostic log.
// Response is retained only while an automatic reply is waiting to be sent.
type TelegramReceipt struct {
	ID           string `gorm:"primaryKey;size:64"`
	ProjectID    uint   `gorm:"index"`
	ConnectionID string `gorm:"index"`
	Status       string `gorm:"size:16"`
	Response     string `gorm:"type:text"`
	SentChunks   int
	RunID        string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
