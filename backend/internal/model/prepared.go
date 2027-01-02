package model

import "time"

// PreparedShow is a show recorded in pieces: tracks of the library, and what somebody says between them. The program puts it
// together and sends it on air by itself. See core/prepared.go.
type PreparedShow struct {
	ID        uint        `gorm:"primaryKey" json:"id"`
	StationID uint        `gorm:"index" json:"station_id"`
	By        string      `json:"by"` // who talks
	Title     string      `json:"title"`
	Pieces    []ShowPiece `gorm:"serializer:json;type:jsonb" json:"pieces"`
	Rev       string      `json:"rev"` // changes each time the pieces do: two pages open on the same show do not overwrite each other
	AirAt     *time.Time  `json:"air_at"`

	State      string      `json:"state"` // empty, waiting, making, ready, failed
	Progress   int         `json:"progress"`
	Error      string      `json:"error"`
	Changed    bool        `json:"changed"`                             // after it was put together
	Made       []ShowPiece `gorm:"serializer:json;type:jsonb" json:"-"` // the pieces as they are in the file
	Length     float64     `json:"length"`                              // of the file
	MediaID    *uint       `json:"media_id"`                            // the file
	PlaylistID *uint       `json:"playlist_id"`                         // what sends it on air
	AiredAt    *time.Time  `json:"aired_at"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
}

// ShowPiece is a track, or something said between two of them.
type ShowPiece struct {
	Key     string  `json:"key"` // of a voice, it is also the name of its file
	MediaID uint    `json:"media_id,omitempty"`
	Title   string  `json:"title,omitempty"`
	Artist  string  `json:"artist,omitempty"`
	Length  float64 `json:"length"`          // what is heard of it
	From    float64 `json:"from,omitempty"`  // where it begins in its file: before that there is silence
	Gain    float64 `json:"gain,omitempty"`  // dB
	Over    float64 `json:"over,omitempty"`  // a voice: how long it talks over the end of the track before
	Under   float64 `json:"under,omitempty"` // a voice: how long before its end the next track begins
	At      float64 `json:"at,omitempty"`    // where it begins in the show
}

// Talk tells whether somebody says it.
func (p ShowPiece) Talk() bool { return p.MediaID == 0 }
