package model

import "time"

// ChartConfig is about the weekly chart: what the listeners liked most, and when it goes on air.
type ChartConfig struct {
	Enabled  bool      `json:"enabled"`
	Air      bool      `json:"air"` // broadcast it as a show, from the last place to the first. Otherwise it is only on the page
	Size     int       `json:"size"`
	Day      int       `json:"day" file:"day"`   // 1 Monday, 7 Sunday
	Time     int       `json:"time" file:"time"` // HHMM
	Votes    int       `json:"votes"`            // how much each of the three counts, from 0 to 10
	Requests int       `json:"requests"`
	Plays    int       `json:"plays"`
	Voice    string    `json:"voice"` // who presents it. Empty: only the tracks
	Speed    float64   `json:"speed"`
	Since    time.Time `json:"since"` // when these settings started: nothing is made up for the time before
}

// ChartWeek is a chart that was closed.
type ChartWeek struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	MadeAt    time.Time  `json:"made_at"`
	AiredAt   *time.Time `json:"aired_at"`
	Rows      []ChartRow `gorm:"serializer:json;type:jsonb" json:"rows"`
}

type ChartRow struct {
	Place    int    `json:"place"`
	Was      int    `json:"was"`   // the place of the week before. 0: it was not there
	Weeks    int    `json:"weeks"` // one after the other, this one included
	MediaID  uint   `json:"media_id"`
	SongID   string `json:"song_id"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Score    int    `json:"score"`
	Votes    int    `json:"votes"`
	Requests int    `json:"requests"`
	Plays    int    `json:"plays"`
	Art      string `gorm:"-" json:"art,omitempty"`
}

// Spoken is a text for the synthetic voice, waiting in the queue.
type Spoken struct {
	Voice string  `json:"voice"`
	Speed float64 `json:"speed"`
	Text  string  `json:"text"`
}

// Quiz is a question for the listeners.
type Quiz struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	Question  string     `json:"question"`
	Choices   []string   `gorm:"serializer:json;type:jsonb" json:"choices"` // to pick from. None: they write it
	Answers   []string   `gorm:"serializer:json;type:jsonb" json:"answers"` // the right ones. None: every answer takes part in the draw
	Prize     string     `json:"prize"`
	Mode      string     `json:"mode"`    // first: the first right answer wins. draw: one is drawn among the right ones
	Minutes   int        `json:"minutes"` // it closes by itself. 0: by hand
	Contact   bool       `json:"contact"` // ask how to reach them
	Chat      bool       `json:"chat"`    // the comments of the lives count too
	Video     bool       `json:"video"`   // show it in the video
	Status    string     `gorm:"index" json:"status"`
	OpenedAt  *time.Time `json:"opened_at"`
	ClosesAt  *time.Time `json:"closes_at"`
	ClosedAt  *time.Time `json:"closed_at"`
	WinnerID  *uint      `json:"winner_id"`
	Passed    []uint     `gorm:"serializer:json;type:jsonb" json:"-"` // who won and did not answer
	CreatedAt time.Time  `json:"created_at"`

	Total  int64       `gorm:"-" json:"total"`
	Right  int64       `gorm:"-" json:"right"`
	Winner *QuizAnswer `gorm:"-" json:"winner"`
}

type QuizAnswer struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	QuizID    uint      `gorm:"uniqueIndex:idx_quiz_who,priority:1" json:"quiz_id"`
	Who       string    `gorm:"uniqueIndex:idx_quiz_who,priority:2" json:"-"` // one answer each
	Name      string    `json:"name"`
	Contact   string    `json:"contact"`
	Text      string    `json:"text"`
	Right     bool      `json:"right"`
	Place     string    `json:"place"` // page, or the platform of the live
	CreatedAt time.Time `json:"created_at"`
	Quiz      *Quiz     `gorm:"constraint:OnDelete:CASCADE" json:"-"`
}

// VenueNight is what stays of an evening with the audience in the room: totals, and nothing about who was there.
type VenueNight struct {
	ID        uint         `gorm:"primaryKey" json:"id"`
	StationID uint         `gorm:"index" json:"station_id"`
	StartedAt time.Time    `json:"started_at"`
	EndedAt   time.Time    `json:"ended_at"`
	People    int          `json:"people"` // phones that came in
	Peak      int          `json:"peak"`   // at the same time
	Votes     int          `json:"votes"`
	Clapping  int          `json:"clapping"` // at the same time, at most
	Messages  int          `json:"messages"`
	Shown     int          `json:"shown"`
	Asked     []VenueAsked `gorm:"serializer:json;type:jsonb" json:"asked"`
}

type VenueAsked struct {
	Question string   `json:"question"`
	Choices  []string `json:"choices"`
	Votes    []int    `json:"votes"`
}
