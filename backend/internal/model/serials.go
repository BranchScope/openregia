package model

import "time"

// Serial is a long recording that goes on air a part at a time, always at the same hour. See core/serials.go.
type Serial struct {
	ID        uint         `gorm:"primaryKey" json:"id"`
	StationID uint         `gorm:"index" json:"station_id"`
	MediaID   uint         `gorm:"index" json:"media_id"` // the whole recording
	Title     string       `json:"title"`
	Length    float64      `json:"length"`                                    // of it
	Marks     []SerialMark `gorm:"serializer:json;type:jsonb" json:"marks"`   // the chapters written in the file
	Quiet     [][2]float64 `gorm:"serializer:json;type:jsonb" json:"quiet"`   // where it can be cut, and how bad it would be from 0 to 1
	Parts     []SerialPart `gorm:"serializer:json;type:jsonb" json:"parts"`
	Minutes   int          `json:"minutes"`     // how long a part should be
	Chapters  bool         `json:"by_chapters"` // one chapter, one part

	Time   int     `json:"time"` // HHMM
	Days   []int   `gorm:"serializer:json;type:jsonb" json:"days"`
	Begins string  `json:"begins"` // the first day, YYYY-MM-DD. Empty: as soon as it can
	Voice  string  `json:"voice"`  // that says the title and what happened before. Empty: nobody does
	Speed  float64 `json:"speed"`
	IsOn   bool    `json:"is_on"`

	Next       int        `json:"next"` // the part that comes, from 0
	At         float64    `json:"at"`   // it was interrupted here: seconds of that part
	State      string     `json:"state"` // dividing, ready, making, failed
	Error      string     `json:"error"`
	Made       string     `json:"-"` // what the file was made of: when this changes it is made again
	Mute       bool       `json:"mute"` // the voice was not there when it was made
	MadeAt     *time.Time `json:"made_at"`
	Lead       float64    `json:"lead"` // seconds of the voice, before the part
	FileLength float64    `json:"file_length"`
	FileID     *uint      `json:"file_id"` // what goes on air
	PlaylistID *uint      `json:"playlist_id"`
	LastAt     *time.Time `json:"last_at"` // when something of it was heard
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// SerialMark is a chapter of the file.
type SerialMark struct {
	At    float64 `json:"at"`
	Title string  `json:"title"`
}

// SerialPart is what goes on air in a day.
type SerialPart struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Title string  `json:"title"`
	Recap string  `json:"recap"` // what happens in it: it is read before the next one
}
