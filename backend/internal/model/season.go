package model

import "time"

// Season is a special period: Christmas, a festival, the summer. It lies on top of the usual programming while it lasts, and nothing of
// what it changes is ever written over: see Worn.
type Season struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	StartDate string    `json:"start_date"`             // YYYY-MM-DD, like everything here by the clock of the station
	StartTime int       `json:"start_time" file:"time"` // HHMM
	EndDate   string    `json:"end_date"`               // the last day
	EndTime   int       `json:"end_time" file:"time"`   // HHMM. Midnight: when the last day is over
	IsEnabled bool      `json:"is_enabled"`             // otherwise somebody is still working on it
	Quiet     bool      `json:"quiet"`                  // the usual music is off: only what is on here plays
	Theme     string    `json:"theme"`                  // of the public page. Empty: the usual one
	CreatedAt time.Time `json:"created_at"`

	Playlists []SeasonPlaylist `gorm:"serializer:json;type:jsonb" json:"playlists"`
	Clocks    []SeasonClock    `gorm:"serializer:json;type:jsonb" json:"clocks"`
	DJs       []SeasonDJ       `gorm:"column:djs;serializer:json;type:jsonb" json:"djs"`

	Told string `json:"-" file:"-"` // what the team knows: nothing, "on", "over"

	State string    `gorm:"-" json:"state"` // draft, coming, on, over
	From  time.Time `gorm:"-" json:"from"`
	To    time.Time `gorm:"-" json:"to"`

	Show uint `gorm:"-" json:"-" file:"-"` // not a period, but the break of this show: see breaks.go
}

// SeasonPlaylist is a playlist that is on or off in a period, maybe at other times.
type SeasonPlaylist struct {
	PlaylistID uint           `json:"playlist_id" file:"playlist"`
	On         bool           `json:"on"`
	Own        bool           `json:"own"`              // at these times. Otherwise at the usual ones
	Times      []ScheduleItem `json:"times" file:"set"` // none: all the time
}

type SeasonClock struct {
	ClockID uint `json:"clock_id" file:"clock"`
	On      bool `json:"on"`
}

type SeasonDJ struct {
	StreamerID uint           `json:"streamer_id" file:"dj"`
	On         bool           `json:"on"`
	Times      []ScheduleItem `json:"times" file:"set"`
}

// Span is what one period says of one thing.
type Span struct {
	Season   uint
	From, To time.Time
	On, Own  bool
	Times    []ScheduleItem
}

// Worn is what a playlist, a clock or a DJ is from one moment to another: as usual, or as the periods say. The last of them to begin
// decides, and when it is over the one before it does.
type Worn struct {
	On    bool
	Times []ScheduleItem
	Spans []Span // from the first to begin
}

// Look is how something is at a moment.
type Look struct {
	On     bool
	Times  []ScheduleItem
	By     int // the span that says whether it is on. Below zero: none
	TimeBy int // the one whose times are in use
}

func (w *Worn) At(at time.Time) Look {
	l := Look{w.On, w.Times, -1, -1}
	for i, s := range w.Spans {
		if at.Before(s.From) || !at.Before(s.To) {
			continue
		}
		if l.On, l.By = s.On, i; s.Own {
			l.Times, l.TimeBy = s.Times, i
		}
	}
	return l
}

// Dress makes a playlist what it is at a moment.
func (p *Playlist) Dress(at time.Time) {
	if p.Worn != nil {
		l := p.Worn.At(at)
		p.IsEnabled, p.Schedule = l.On, l.Times
	}
}

// IsOn tells whether a clock holds at a moment, and whether it is there for a period: then it comes before the others.
func (c *Clock) IsOn(at time.Time) (on, special bool) {
	if c.Worn == nil {
		return c.IsEnabled, false
	}
	l := c.Worn.At(at)
	return l.On, l.On && l.By >= 0
}
