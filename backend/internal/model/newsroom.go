package model

import "time"

// NewsItem is a piece of news that the station wrote, or took from a site after somebody read it. See core/newsroom.go.
type NewsItem struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	Text      string     `json:"text"`
	Position  int        `json:"position"`
	ExpiresAt *time.Time `json:"expires_at"` // after that nobody reads it. nil: until somebody takes it away
	Source    string     `json:"source"`     // the site it came from
	Origin    string     `json:"origin"`     // the headline it was made of, so that it is not offered again
	ByName    string     `json:"by_name"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Newscast is when the news of the newsroom are read, and how.
type Newscast struct {
	ID         uint    `gorm:"primaryKey" json:"id"`
	StationID  uint    `gorm:"index" json:"station_id"`
	Name       string  `json:"name"`
	Times      []int   `gorm:"serializer:json;type:jsonb" json:"times"` // HHMM
	Days       []int   `gorm:"serializer:json;type:jsonb" json:"days"`
	Most       int     `json:"most"`    // how many news at most
	Opening    string  `json:"opening"` // {station} {time} {day}
	Closing    string  `json:"closing"`
	Voice      string  `json:"voice"`
	Speed      float64 `json:"speed"`
	IntroID    *uint   `json:"intro_id"`
	BedID      *uint   `json:"bed_id"`
	OnlyPeople bool    `json:"only_people"` // when nobody recorded it, no synthetic voice reads it
	Sharp      bool    `json:"sharp"`       // it does not wait for the end of the track
	IsEnabled  bool    `json:"is_enabled"`

	Take     *NewsTake  `gorm:"serializer:json;type:jsonb" json:"take"` // what somebody recorded for the next time
	LastAt   *time.Time `json:"last_at"`                                // the last time it was due
	LastNote string     `json:"last_note"`                              // how that went
	Reminded *time.Time `json:"-"`                                      // the time whoever records was reminded of
}

// NewsTake is a newscast read by a person. It is good for one time only.
type NewsTake struct {
	For    time.Time  `json:"for"`
	By     string     `json:"by"`
	At     time.Time  `json:"at"`
	Length float64    `json:"length"`
	News   []NewsRead `json:"news"`
}

// NewsRead is a piece of news as it was when somebody read it aloud.
type NewsRead struct {
	ID   uint   `json:"id"`
	Text string `json:"text"`
}

// NewsDesk is where the newsroom looks for news.
type NewsDesk struct {
	StationID uint     `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Feeds     []string `gorm:"serializer:json;type:jsonb" json:"feeds"`
	Refused   []string `gorm:"serializer:json;type:jsonb" json:"-"` // headlines that nobody wants to see again
}
