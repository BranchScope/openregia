package model

import "time"

// Computer is one that makes the live videos of the station in place of the server.
type Computer struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	Name      string     `json:"name"`
	Upload    int        `json:"upload"` // Mbit/s its line can send. 0: all it needs
	IsEnabled bool       `json:"is_enabled"`
	KeyHash   string     `gorm:"uniqueIndex" json:"-"`
	Key       string     `gorm:"serializer:secret" json:"-"`
	System    string     `json:"system"`
	Card      string     `json:"card"`  // the graphics card, as it calls itself
	Codec     string     `json:"codec"` // what it encodes with
	SeenAt    *time.Time `json:"seen_at"`
	CreatedAt time.Time  `json:"created_at"`

	Online bool     `gorm:"-" json:"online"`
	Works  int      `gorm:"-" json:"works"` // videos it is making right now
	Up     int      `gorm:"-" json:"up"`    // kbps that arrive from it
	Down   int      `gorm:"-" json:"down"`
	Makes  []string `gorm:"-" json:"makes"` // 1080p60 and the like
	Newer  []string `gorm:"-" json:"newer"` // hevc, av1: what it can make besides H.264
}
