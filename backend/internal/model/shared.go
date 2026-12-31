package model

import (
	"fmt"
	"time"
)

// GivenShow is a show that another radio may broadcast too.
type GivenShow struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	ShowID    uint       `gorm:"index" json:"show_id"`
	Key       string     `gorm:"serializer:secret" json:"-"`
	Hash      string     `gorm:"uniqueIndex" json:"-"` // of the key, to find it
	Partner   string     `json:"partner"`              // the radio that takes it, as it says of itself
	Page      string     `json:"page"`
	Listeners int        `json:"listeners"`
	OnAir     bool       `json:"on_air"` // over there, the last time it asked
	SeenAt    *time.Time `json:"seen_at"`
	CreatedAt time.Time  `json:"created_at"`
	Show      *Show      `gorm:"constraint:OnDelete:CASCADE" json:"-"`

	Name string `gorm:"-" json:"name"`
	Link string `gorm:"-" json:"link"`
}

// Tag marks the player of the radio that takes it, among those who listen.
func (g *GivenShow) Tag() string { return fmt.Sprintf("shared-%d", g.ID) }

// TakenShow is a show of another radio that this one broadcasts, at the times decided over there.
type TakenShow struct {
	ID        uint         `gorm:"primaryKey" json:"id"`
	StationID uint         `gorm:"index" json:"station_id"`
	Link      string       `gorm:"serializer:secret" json:"-"`
	Name      string       `json:"name"`
	Text      string       `json:"text"`
	From      string       `json:"from"` // the other radio
	Page      string       `json:"page"`
	Stream    string       `gorm:"serializer:secret" json:"-"`
	Times     []SharedTime `gorm:"serializer:json;type:jsonb" json:"times"`
	IsEnabled bool         `json:"is_enabled"`
	Error     string       `json:"error"`
	CheckedAt *time.Time   `json:"checked_at"`
	AiredAt   *time.Time   `json:"aired_at"`
	CreatedAt time.Time    `json:"created_at"`

	OnAir bool `gorm:"-" json:"on_air"`
}

type SharedTime struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}
