package model

import (
	"time"

	"openregia/internal/xray"
)

// MediaXray is what was found inside a file. A track without faults is here too: it was looked at.
type MediaXray struct {
	MediaID  uint         `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Media    *Media       `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Faults   []xray.Fault `gorm:"serializer:json;type:jsonb" json:"faults"`
	Worst    int          `gorm:"index" json:"-"`                      // place of the worst one in xray.Kinds, from 1. 0: nothing
	AsIs     bool         `gorm:"not null;default:false" json:"as_is"` // somebody decided to leave it as it is
	Codec    string       `json:"codec"`
	Kbps     int          `json:"kbps"`
	Lossless bool         `json:"lossless"`
	LookedAt time.Time    `json:"looked_at"`
}
