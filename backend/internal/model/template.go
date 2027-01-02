package model

import "time"

// Template is something that works in a station, kept ready for another one: see api/templates.go. It outlives the station it comes from.
type Template struct {
	ID        uint              `gorm:"primaryKey" json:"id"`
	UserID    uint              `gorm:"index" json:"-"` // who kept it
	Origin    uint              `gorm:"index" json:"-"`
	From      string            `gorm:"column:from_name" json:"from"` // the name of that station
	Kind      string            `json:"kind"`                         // playlist, clock, show, theme, period
	Name      string            `json:"name"`
	Data      string            `json:"-"`                                      // a piece of the station in a file. A theme: as it is in the branding
	With      []TemplatePart    `gorm:"serializer:json;type:jsonb" json:"with"` // what it needs, and goes along
	Tracks    map[string][]uint `gorm:"serializer:json;type:jsonb" json:"-"`    // of its playlists, by name
	CreatedAt time.Time         `json:"created_at"`

	By   string `gorm:"-" json:"by"`
	Mine bool   `gorm:"-" json:"mine"` // who asks can rename it and delete it
}

type TemplatePart struct {
	Part string `json:"part"`
	Name string `json:"name"`
}
