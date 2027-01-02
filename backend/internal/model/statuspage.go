package model

import "time"

// StatusPage is the page that says to everybody whether the station works. It counts from when it is turned on.
type StatusPage struct {
	On     bool       `json:"on"`
	Hide   []string   `json:"hide"` // sound, video: what the page does not speak of
	Line   string     `json:"line"` // what the station has to say
	LineAt *time.Time `json:"line_at" file:"-"`
}

// StatusStop is a time in which something did not work, as the program saw it. Of the kind "watch": a time in which it was looking.
type StatusStop struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index:idx_status_stops,priority:1" json:"-"`
	What      string     `json:"what"` // air, sound, video, page, watch
	Begins    time.Time  `gorm:"index:idx_status_stops,priority:2" json:"begins"`
	Ends      *time.Time `json:"ends"` // none: it goes on. Of a watch: the last time it looked
	Why       string     `json:"why"`  // chosen, planned, update, restart, spare, outside. Empty: nobody knows
	Note      string     `json:"note"` // what the station says of it
}

// StatusWork is something planned, that people are told about before.
type StatusWork struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"-"`
	Begins    time.Time `json:"begins"`
	Ends      time.Time `json:"ends"`
	Parts     []string  `gorm:"serializer:json;type:jsonb" json:"parts"` // what may stop: air, sound, video, page
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"-"`
}
