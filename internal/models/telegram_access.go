package models

type TelegramMember struct {
	Session string `json:"session"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Owner   bool   `json:"owner,omitempty"`
}

type TelegramAccess struct {
	ConnectionID  string           `gorm:"primaryKey;size:128" json:"-"`
	ProjectID     uint             `gorm:"index" json:"-"`
	Members       []TelegramMember `gorm:"serializer:json;type:text" json:"members"`
	Digest        string           `json:"-"`
	Expires       int64            `json:"expires"`
	Attempts      int              `json:"attempts"`
	OwnerSession  string           `json:"-"`
	CLI           string           `json:"-"`
	CLIForMembers bool             `gorm:"not null;default:false" json:"-"`
	Pattern       string           `json:"-"`
	Revision      uint64           `json:"-"`
}
