package model

import (
	"time"

	"openregia/internal/eye"
)

// Eye listens to a station from outside, and tells when it is gone. With an address it is this server that listens to another radio;
// without one it is a computer of theirs that listens to this one.
type Eye struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	Name      string     `json:"name"`
	Address   string     `json:"address"`
	Page      string     `json:"-"` // what was found at the address
	Stream    string     `json:"-"`
	Minutes   int        `json:"minutes"`  // without sound, before it tells
	Telegram  bool       `json:"telegram"` // to the people of the station who are connected to the bot
	Emails    []string   `gorm:"serializer:json;type:jsonb" json:"emails"`
	IsEnabled bool       `json:"is_enabled"`
	KeyHash   string     `gorm:"uniqueIndex" json:"-"`
	Key       string     `gorm:"serializer:secret" json:"-"`
	OwnHash   string     `json:"-"` // of what the program made up by itself: nobody else can use its key
	System    string     `json:"system"`
	SeenAt    *time.Time `json:"seen_at"`
	State     eye.State  `gorm:"serializer:json;type:jsonb" json:"-"`
	Until     *time.Time `json:"until"` // the certificate
	Deaf      bool       `json:"deaf"`  // it does not hear the silence
	Error     string     `json:"error"` // why it could not write
	CreatedAt time.Time  `json:"created_at"`

	What  string     `gorm:"-" json:"what"`  // what is wrong now, in words
	Since *time.Time `gorm:"-" json:"since"` // from when
	Told  bool       `gorm:"-" json:"told"`
}
