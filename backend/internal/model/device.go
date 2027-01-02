package model

import "time"

// Device is a phone or a computer where somebody of the team wants to know what happens at their stations.
type Device struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	UserID    uint       `gorm:"index" json:"-"`
	Session   string     `gorm:"index" json:"-"` // who signs out there gets nothing more there
	Endpoint  string     `gorm:"uniqueIndex" json:"-"`
	Key       string     `json:"-"`
	Auth      string     `json:"-"`
	Name      string     `json:"name"`
	Locale    string     `json:"-"`
	RangAt    *time.Time `json:"rang_at"` // the last message that arrived there

	Here bool `gorm:"-" json:"here"` // the one they are looking from
}

// DeviceChoice is what somebody does not want to be told on their devices. Without a row, they are told everything they may know.
type DeviceChoice struct {
	UserID   uint     `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Off      []string `gorm:"serializer:json;type:jsonb" json:"off"`      // kinds
	Stations []uint   `gorm:"serializer:json;type:jsonb" json:"stations"` // that stay silent
}
