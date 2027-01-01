package model

import "time"

// LiveVideo is a platform where the station goes live with a video: YouTube, Twitch, Instagram...
type LiveVideo struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Address   string `gorm:"serializer:secret" json:"address"` // only when the platform gives a different one to everybody
	Key       string `gorm:"serializer:secret" json:"key"`
	Shape     string `json:"shape"`    // horizontal, vertical
	Quality   string `json:"quality"`  // 2160 to 360
	Frames    string `json:"frames"`   // pictures a second: 50, 60, auto; empty: 30
	Codec     string `json:"codec"`    // hevc, av1: a computer makes them; empty: H.264
	Together  string `json:"together"` // with the station's one video for several platforms: yes, no; empty: as usual for the platform
	IsEnabled bool   `json:"is_enabled"`

	// What it takes to ask the platform how many people are watching. Optional.
	Channel   string `json:"channel" file:"-"`
	AppID     string `json:"app_id" file:"-"`
	AppSecret string `gorm:"serializer:secret" json:"app_secret"`

	Status    string     `gorm:"-" json:"status"` // off, connecting, on_air, error
	Error     string     `gorm:"-" json:"error"`
	Instead   string     `gorm:"-" json:"instead"` // why H.264 goes out in place of that codec: see video.State
	Since     *time.Time `gorm:"-" json:"since"`
	Viewers   *int       `gorm:"-" json:"viewers"`
	Uncounted string     `gorm:"-" json:"uncounted"` // why the viewers are not known
}

// ViewerSample is how many people followed the station on another platform, during five minutes.
type ViewerSample struct {
	ID        uint      `gorm:"primaryKey"`
	StationID uint      `gorm:"uniqueIndex:idx_viewers,priority:1"`
	Kind      string    `gorm:"uniqueIndex:idx_viewers,priority:2"` // live, call, all (everybody, listeners of the station included)
	RefID     uint      `gorm:"uniqueIndex:idx_viewers,priority:3"`
	Moment    time.Time `gorm:"uniqueIndex:idx_viewers,priority:4"`
	Platform  string
	Name      string // it stays readable after the live or the call has been deleted
	Max       int
	Avg       float64
	Samples   int // one a minute
}

// TrackLyrics are the lyrics found for a track, with their times. Empty text: looked for, not found.
type TrackLyrics struct {
	MediaID   uint `gorm:"primaryKey"`
	SongID    string
	Text      string
	CheckedAt time.Time
}

// Clip is a short video for social media, cut from the recording of a show.
type Clip struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	SessionID uint      `gorm:"index" json:"session_id"`
	Title     string    `json:"title"`
	From      float64   `gorm:"column:from_sec" json:"from"` // seconds of the recording
	To        float64   `gorm:"column:to_sec" json:"to"`
	Shape     string    `json:"shape"`  // tall, wide
	Status    string    `json:"status"` // waiting, working, ready, error
	Progress  float64   `json:"progress"`
	Error     string    `json:"error"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}
