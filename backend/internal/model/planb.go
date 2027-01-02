package model

import "time"

// PlanB is what goes on air when the host of a show is not there. A station has one, and a show can have its own.
type PlanB struct {
	On         bool      `json:"is_enabled"`
	Minutes    int       `json:"minutes"` // after its time
	Drops      bool      `json:"drops"`   // also when a live is cut off and does not come back
	What       string    `json:"what"`    // playlist, rerun, prepared
	PlaylistID uint      `json:"playlist_id" file:"playlist"`
	SessionID  uint      `json:"session_id" file:"-"` // the recording. 0: the last one of the same show
	Again      bool      `json:"again"`               // the station says that its recordings may go on air again
	PreparedID uint      `json:"prepared_id" file:"-"`
	Before     string    `json:"before"` // what comes first: nothing, words, track
	Words      string    `json:"words"`
	Voice      string    `json:"voice"`
	MediaID    uint      `json:"media_id" file:"track"`
	Since      time.Time `json:"since" file:"-"` // when it was turned on: nobody was missing before
}

// PlanRun is a time when it was needed.
type PlanRun struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"-"`
	StreamerID uint       `gorm:"index" json:"streamer_id"`
	ShowID     uint       `json:"show_id"`
	SessionID  uint       `json:"session_id"` // the live that was cut off. 0: nobody came
	Start      time.Time  `json:"start"`      // of the show
	End        time.Time  `gorm:"column:until" json:"end"`
	StartedAt  time.Time  `gorm:"index" json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	How        string     `json:"how"`  // it ended: host, time, over, stopped, failed
	What       string     `json:"what"` // empty: it could not start, and the title says why
	Title      string     `json:"title"`
	Of         *time.Time `json:"of"` // when the recording was made
	PlaylistID uint       `json:"playlist_id"`
	Block      string     `json:"-"`
}
