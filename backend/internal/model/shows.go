package model

import "time"

// Show is what people know as one program, whatever it is made of.
type Show struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	StationID   uint       `gorm:"index" json:"station_id"`
	Name        string     `json:"name"`
	Text        string     `json:"text"`
	Hosts       []string   `gorm:"serializer:json;type:jsonb" json:"hosts"`
	Playlists   []uint     `gorm:"serializer:json;type:jsonb" json:"playlists" file:"playlist"` // its times are those of these playlists
	Streamers   []uint     `gorm:"serializer:json;type:jsonb" json:"streamers" file:"dj"`       // and of these DJs
	PodcastID   *uint      `json:"podcast_id" file:"podcast"`
	AutoPublish bool       `json:"auto_publish"` // every new recording becomes an episode by itself
	Alerts      bool       `json:"alerts"`       // people can ask to know when it starts
	IsEnabled   bool       `json:"is_enabled"`
	ArtAt       int64      `json:"art_updated_at"`
	CreatedAt   time.Time  `json:"created_at"`
	AlertedAt   *time.Time `json:"-"`

	Announce     int        `json:"announce"` // minutes before the start when the integrations announce it: 0 the usual 30, -1 never
	AnnouncedFor *time.Time `json:"-"`        // the start already announced

	Art       string     `gorm:"-" json:"art"`
	Times     int        `gorm:"-" json:"times"` // in the next seven days
	Next      *time.Time `gorm:"-" json:"next"`
	Followers int64      `gorm:"-" json:"followers"`
}

// PushSub is a browser that wants to know when some shows start. Nothing says whose it is.
type PushSub struct {
	ID        uint   `gorm:"primaryKey"`
	StationID uint   `gorm:"uniqueIndex:idx_push,priority:1"`
	Endpoint  string `gorm:"uniqueIndex:idx_push,priority:2"`
	Key       string
	Auth      string
	Shows     []uint `gorm:"serializer:json;type:jsonb"`
	Events    []uint `gorm:"serializer:json;type:jsonb"` // the ones to be reminded of
	Locale    string
	CreatedAt time.Time
}
