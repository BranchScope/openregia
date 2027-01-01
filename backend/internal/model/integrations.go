package model

import "time"

type Webhook struct {
	ID        uint              `gorm:"primaryKey" json:"id"`
	StationID uint              `gorm:"index" json:"station_id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	IsEnabled bool              `json:"is_enabled"`
	Triggers  []string          `gorm:"serializer:json;type:jsonb" json:"triggers"`
	Config    map[string]string `gorm:"serializer:secret;type:jsonb" json:"config"`
	LastSent  *time.Time        `json:"last_sent"`
	LastError string            `json:"last_error" file:"-"`
}

type SftpUser struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	StationID    uint   `gorm:"index" json:"station_id"`
	Username     string `gorm:"uniqueIndex" json:"username"`
	PasswordHash string `json:"-"`
	PublicKeys   string `json:"public_keys"`
	Password     string `gorm:"-" json:"password,omitempty"`
}
