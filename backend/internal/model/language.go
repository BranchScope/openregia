package model

import "time"

// Language is another language of the station: an address where the voice of an interpreter goes over the sound of the station.
type Language struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"uniqueIndex:idx_language_mount,priority:1" json:"-"`
	Name      string    `json:"name"`                                                   // as the listeners read it
	Mount     string    `gorm:"uniqueIndex:idx_language_mount,priority:2" json:"mount"` // the end of its address
	Lower     int       `json:"lower"`                                                  // dB taken from the station while the interpreter talks
	IsEnabled bool      `json:"is_enabled"`
	Key       string    `gorm:"serializer:secret" json:"key"` // opens the page of the interpreter
	KeyHash   string    `gorm:"index" json:"-"`
	CreatedAt time.Time `json:"created_at"`

	Here      string `gorm:"-" json:"here"` // who is interpreting now
	Listeners int    `gorm:"-" json:"listeners"`
	URL       string `gorm:"-" json:"url"`
}
