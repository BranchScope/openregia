package model

import "time"

// SmartHome is the broker that a station tells how things are, for the lamps and the buttons of a house. See core/home.go.
type SmartHome struct {
	ID        uint   `gorm:"primaryKey" json:"-"`
	StationID uint   `gorm:"uniqueIndex" json:"-"`
	IsEnabled bool   `json:"is_enabled"`
	Address   string `json:"address"` // with the port, when it is not the usual one
	Secure    bool   `json:"secure"`
	User      string `json:"user"`
	Password  string `gorm:"serializer:secret" json:"password"`
	Topic     string `json:"topic"`   // everything of this station is written under here
	Buttons   bool   `json:"buttons"` // who is at home can press them too
	Now       bool   `json:"now"`     // a jingle cuts the track that is playing, instead of waiting for its end
}

// DeckKey is an address that does one thing, for a key of a Stream Deck or of anything that can open an address.
type DeckKey struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	Name      string     `json:"name"`
	Do        string     `json:"do"`     // mic, pad, skip, automation, light, listeners
	Target    uint       `json:"target"` // the jingle button, or the automation
	Now       bool       `json:"now"`    // as in SmartHome
	Key       string     `gorm:"serializer:secret" json:"key"`
	Hash      string     `gorm:"uniqueIndex" json:"-"`
	UsedAt    *time.Time `json:"used_at"`
}
