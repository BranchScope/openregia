package model

import "time"

type QueueItem struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"station_id"`
	Position   int        `json:"position"`
	MediaID    *uint      `gorm:"index" json:"media_id"`
	PlaylistID *uint      `gorm:"index" json:"playlist_id"`
	RequestID  *uint      `json:"request_id"`
	CampaignID *uint      `gorm:"index" json:"campaign_id"`
	AnnounceID *uint      `json:"announce_id"`
	MessageID  *uint      `json:"message_id"`                             // the voice of a listener
	NewscastID *uint      `json:"newscast_id"`                            // the news of the newsroom
	Host       bool       `json:"host"`                                   // the synthetic voice that presents the tracks
	Says       *Spoken    `gorm:"serializer:json;type:jsonb" json:"says"` // words for that voice, already written
	URI        string     `json:"-"`
	SongID     string     `json:"song_id"`
	Title      string     `json:"title"`
	Artist     string     `json:"artist"`
	Album      string     `json:"album"`
	Duration   float64    `json:"duration"`
	Manual     bool       `json:"manual"` // chosen by a person: never regenerate it
	IsJingle   bool       `json:"is_jingle"`
	Sent       bool       `json:"sent"` // already handed to Liquidsoap
	PlayAt     time.Time  `json:"play_at"`
	CreatedAt  time.Time  `json:"created_at"`
	Playlist   *Playlist  `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Media      *Media     `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Source     string     `gorm:"-" json:"source"`
	Log        []string   `gorm:"serializer:json;type:jsonb" json:"log"`
	Block      string     `json:"block"` // tracks of the same lineup block: they always stay together
	SentAt     *time.Time `json:"-"`
	Prepared   bool       `json:"-"` // a show recorded in pieces
}

type SongHistory struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	StationID      uint       `gorm:"index:idx_hist,priority:1" json:"station_id"`
	StartedAt      time.Time  `gorm:"index:idx_hist,priority:2" json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	SongID         string     `gorm:"index" json:"song_id"`
	MediaID        *uint      `gorm:"index" json:"media_id"`
	PlaylistID     *uint      `gorm:"index" json:"playlist_id"`
	StreamerID     *uint      `json:"streamer_id"`
	RequestID      *uint      `json:"request_id"`
	CampaignID     *uint      `gorm:"index" json:"campaign_id"`
	AnnounceID     *uint      `json:"announce_id"`
	Host           bool       `json:"host"`
	Relayed        string     `json:"relayed"` // the show and the radio it came from, when it is another one
	Title          string     `json:"title"`
	Artist         string     `json:"artist"`
	Album          string     `json:"album"`
	Duration       float64    `json:"duration"`
	ListenersStart int        `json:"listeners_start"`
	ListenersEnd   int        `json:"listeners_end"`
	Unique         int        `gorm:"column:unique_listeners" json:"unique_listeners"`
	Delta          int        `json:"delta"`
	Visible        bool       `json:"visible"`
	Listened       *float64   `gorm:"column:listen_seconds" json:"listen_seconds"` // seconds listened, added up over everyone; nil until the track is over

	Areas map[string]int `gorm:"serializer:json;type:jsonb" json:"areas,omitempty"` // how many heard each version of an ad
}

// PastCredit is who wrote and who recorded a track that was on air and is not in the library any more.
type PastCredit struct {
	MediaID  uint `gorm:"primaryKey;autoIncrement:false"`
	Composer string
	Label    string
	ISRC     string `gorm:"column:isrc"`
}

type SongRequest struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	MediaID   uint       `gorm:"index" json:"media_id"`
	IPHash    string     `gorm:"index" json:"-"`
	Name      string     `json:"name"`
	Message   string     `json:"message"`
	Approved  *bool      `json:"approved"`                               // everybody can read the message. nil: nobody decided yet
	Accepted  bool       `gorm:"not null;default:false" json:"accepted"` // somebody of the station said yes: only then it joins the queue
	CreatedAt time.Time  `json:"created_at"`
	PlayedAt  *time.Time `json:"played_at"`
	Media     *Media     `gorm:"constraint:OnDelete:CASCADE" json:"media"`
}

type SongVote struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"uniqueIndex:idx_vote,priority:1" json:"station_id"`
	SongID    string    `gorm:"uniqueIndex:idx_vote,priority:2" json:"song_id"`
	IPHash    string    `gorm:"uniqueIndex:idx_vote,priority:3" json:"-"`
	Value     int       `json:"value"`
	Title     string    `json:"title"`
	Artist    string    `json:"artist"`
	CreatedAt time.Time `json:"created_at"`
}
