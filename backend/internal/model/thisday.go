package model

import "time"

// PastMark is what a station decided about a moment of its past: not that one, or played again. See core/thisday.go.
type PastMark struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"uniqueIndex:idx_past,priority:1" json:"-"`
	Key       string     `gorm:"uniqueIndex:idx_past,priority:2" json:"key"`
	Hidden    bool       `json:"hidden"`
	MediaID   *uint      `json:"media_id"` // the piece, once it was cut
	AiredAt   *time.Time `json:"aired_at"` // the last time it was sent on air
}

// PastMorning is the message of the morning with what was on air a year ago, and the voice that says it before a moment is played again.
type PastMorning struct {
	StationID uint    `gorm:"primaryKey;autoIncrement:false" json:"-"`
	IsOn      bool    `json:"is_on"`
	Time      int     `json:"time"` // HHMM
	Voice     string  `json:"voice"`
	Speed     float64 `json:"speed"`
	Last      string  `json:"-"` // the day of the last message
}
