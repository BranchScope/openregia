package model

import "time"

// MusicSource is a place where the stations look for music they do not have yet.
type MusicSource struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	Kind      string `json:"kind"` // youtube, jamendo, subsonic
	Name      string `json:"name"`
	Address   string `json:"address"`
	User      string `gorm:"column:username" json:"user"`
	Password  string `gorm:"serializer:secret" json:"password"` // or the key
	IsEnabled bool   `json:"is_enabled"`
	Away      bool   `gorm:"not null;default:false" json:"away"` // another computer takes the songs and sends them here

	Seen *time.Time `gorm:"-" json:"seen"` // when that computer last asked for work
}

// Fetch is a song that was chosen outside, until it is in the library.
type Fetch struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"station_id"`
	SourceID   uint       `json:"source_id"`
	Ref        string     `json:"ref"` // what the source calls it
	Title      string     `json:"title"`
	Artists    []string   `gorm:"serializer:json;type:jsonb" json:"artists"`
	Album      string     `json:"album"`
	Cover      string     `json:"cover"`
	Seconds    float64    `json:"seconds"`
	Folder     string     `json:"folder"`
	PlaylistID *uint      `json:"playlist_id"`
	MP3        bool       `gorm:"column:mp3" json:"mp3"` // 320 kbit/s, instead of the file as it is
	Status     string     `gorm:"index" json:"status"`   // waiting, taking, ready, error
	Error      string     `json:"error"`
	MediaID    *uint      `json:"media_id"`
	CreatedAt  time.Time  `json:"created_at"`
	TakenAt    *time.Time `json:"-"` // when somebody started to work on it
}
