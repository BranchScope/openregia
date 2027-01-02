package model

import "time"

// ShiftLog is the sheet of a live show: what went on air, who wrote, what broke, and two lines of who hosted for who comes next. What the
// listeners wrote stays in their messages, and goes away with them.
type ShiftLog struct {
	ID         uint           `gorm:"primaryKey" json:"id"`
	StationID  uint           `gorm:"index:idx_shift_log,priority:1" json:"-"`
	StreamerID uint           `gorm:"index" json:"streamer_id"`
	ShowID     uint           `json:"show_id"`
	Host       string         `json:"host"`
	Show       string         `json:"show"`
	Sessions   []uint         `gorm:"serializer:json;type:jsonb" json:"sessions"` // who comes back after a break is still in the same show
	StartedAt  time.Time      `gorm:"index:idx_shift_log,priority:2" json:"started_at"`
	EndedAt    *time.Time     `json:"ended_at"`
	Tracks     []ShiftTrack   `gorm:"serializer:json;type:jsonb" json:"tracks"`
	Played     int            `json:"played"` // how many tracks, even when the list is cut
	Messages   int            `json:"messages"`
	Voices     int            `json:"voices"` // of those, the recorded ones
	Calls      int            `json:"calls"`
	Guests     int            `json:"guests"`
	Troubles   []ShiftTrouble `gorm:"serializer:json;type:jsonb" json:"troubles"`
	Peak       int            `json:"peak"`
	PeakAt     *time.Time     `json:"peak_at"`
	Notes      string         `json:"notes"`
	NotedBy    string         `json:"noted_by"`
	NotedAt    *time.Time     `json:"noted_at"`
}

type ShiftTrack struct {
	At     time.Time `json:"at"`
	Title  string    `json:"title"`
	Artist string    `json:"artist"`
}

// ShiftTrouble is something that broke: cut, silence, engine, plan.
type ShiftTrouble struct {
	Kind string     `json:"kind"`
	How  string     `json:"how,omitempty"` // of a live that was cut off: see planb.go. Of the plan B: what was on air
	At   time.Time  `json:"at"`
	End  *time.Time `json:"end"`
}

// ShiftLogConfig is for the whole station.
type ShiftLogConfig struct {
	Days int `json:"days"` // how long the sheets are kept. 0: nobody writes them
}
