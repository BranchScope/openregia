package model

import (
	"time"

	"openregia/internal/audio"
)

type Podcast struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	StationID     uint      `gorm:"index" json:"station_id"`
	StorageID     uint      `json:"storage_id"`
	GUID          string    `json:"guid"`
	Title         string    `json:"title"`
	Link          string    `json:"link"`
	Description   string    `json:"description"`
	Language      string    `json:"language"`
	Author        string    `json:"author"`
	Email         string    `json:"email" file:"-"`
	Categories    []string  `gorm:"serializer:json;type:jsonb" json:"categories"`
	Explicit      bool      `json:"explicit"`
	IsEnabled     bool      `json:"is_enabled"`
	Source        string    `json:"source"` // manual, playlist
	PlaylistID    *uint     `json:"playlist_id" file:"playlist"`
	AutoPublish   bool      `json:"auto_publish"`
	AllowDownload bool      `json:"allow_download"` // the button on the page; podcast apps download anyway
	ArtAt         int64     `json:"art_updated_at"`
	CreatedAt     time.Time `json:"created_at"`
	Episodes      int64     `gorm:"-" json:"episodes"`
}

type Episode struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	PodcastID   uint       `gorm:"index" json:"podcast_id"`
	GUID        string     `json:"guid"`
	Title       string     `json:"title"`
	Link        string     `json:"link"`
	Description string     `json:"description"`
	Season      int        `json:"season"`
	Number      int        `json:"number"`
	Explicit    bool       `json:"explicit"`
	PublishAt   *time.Time `json:"publish_at"`
	CreatedAt   time.Time  `json:"created_at"`
	MediaPath   string     `json:"media_path"`
	MediaName   string     `json:"media_name"`
	Mime        string     `json:"mime"`
	Size        int64      `json:"size"`
	Length      float64    `json:"length"`
	MediaID     *uint      `gorm:"index" json:"media_id"` // episode taken from the library
	ArtAt       int64      `json:"art_updated_at"`

	Chapters []Chapter `gorm:"serializer:json;type:jsonb" json:"chapters"`

	RecordingID *uint       `gorm:"index" json:"-"`                      // the recording its sound was made from
	Cuts        []audio.Cut `gorm:"serializer:json;type:jsonb" json:"-"` // without these pieces

	Podcast     *Podcast `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	IsPublished bool     `gorm:"-" json:"is_published"`
}

// Chapter is a part of an episode: from a second on, until the next one.
type Chapter struct {
	At    float64 `json:"at"`
	Title string  `json:"title"`
}
