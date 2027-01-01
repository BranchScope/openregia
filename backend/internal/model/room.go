package model

import "time"

// RoomConfig is the listeners' room: a chat next to the player.
type RoomConfig struct {
	Enabled bool     `json:"enabled"`
	Free    bool     `json:"free"`   // messages appear without waiting for a yes
	Links   bool     `json:"links"`  // they can hold addresses
	Paused  bool     `json:"paused"` // only who keeps order writes
	Slow    int      `json:"slow"`   // seconds between two messages of the same person
	Keep    int      `json:"keep"`   // hours, then a message is deleted. 0: nobody has ever turned the room on
	Words   []string `json:"words"`  // never accepted
	Welcome string   `json:"welcome"`
}

// RoomPerson is somebody who writes in the room: a nickname and a key that only their browser knows.
type RoomPerson struct {
	ID          uint   `gorm:"primaryKey"`
	StationID   uint   `gorm:"not null;uniqueIndex:room_name,priority:1"`
	Plain       string `gorm:"not null;uniqueIndex:room_name,priority:2"` // the nickname without what makes two of them only look different
	Nick        string `gorm:"not null"`
	KeyHash     string `gorm:"not null;uniqueIndex"`
	Net         string // a hash of where they connect from, to recognize who was banned
	MutedUntil  *time.Time
	BannedUntil *time.Time
	SeenAt      time.Time `gorm:"index"`
	Station     *Station  `gorm:"constraint:OnDelete:CASCADE"`
}

// RoomMessage is a message of the room. Without PersonID it was written by who keeps order.
type RoomMessage struct {
	ID        uint  `gorm:"primaryKey"`
	StationID uint  `gorm:"not null;index"`
	PersonID  *uint `gorm:"index"`
	Nick      string
	Text      string
	ShownAt   *time.Time // nil: it waits for a yes
	CreatedAt time.Time
	Person    *RoomPerson `gorm:"constraint:OnDelete:CASCADE"`
	Station   *Station    `gorm:"constraint:OnDelete:CASCADE"`
}
