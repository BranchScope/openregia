package model

import (
	"time"

	"gorm.io/gorm"
)

// Campaign is an advertiser: its recordings play a number of times a day, spread over the hours it chose.
type Campaign struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	Name      string    `json:"name"`
	Sector    string    `json:"sector"`     // two campaigns of the same sector keep their distance
	StartDate string    `json:"start_date"` // YYYY-MM-DD or empty
	EndDate   string    `json:"end_date"`
	Days      []int     `gorm:"serializer:json;type:jsonb" json:"days"` // 1=Monday … 7=Sunday, empty: every day
	StartTime int       `json:"start_time"`                             // HHMM. The same as the end: all day
	EndTime   int       `json:"end_time"`
	PerDay    int       `json:"per_day"`
	Spots     []uint    `gorm:"serializer:json;type:jsonb" json:"spots"` // media, one after the other
	Notes     string    `json:"notes"`
	IsEnabled bool      `json:"is_enabled"`
	CreatedAt time.Time `json:"created_at"`

	Today int            `gorm:"-" json:"today"` // plays
	Total int            `gorm:"-" json:"total"`
	Files []CampaignSpot `gorm:"-" json:"files"`
}

type CampaignSpot struct {
	ID     uint    `json:"id"`
	Title  string  `json:"title"`
	Length float64 `json:"length"`
}

// Announcement is something a synthetic voice says at a minute of the hour, such as the time and the weather.
type Announcement struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"station_id"`
	Name      string  `json:"name"`
	Minute    int     `json:"minute"`
	Days      []int   `gorm:"serializer:json;type:jsonb" json:"days"`
	StartTime int     `json:"start_time"` // HHMM. The same as the end: all day
	EndTime   int     `json:"end_time"`
	Voice     string  `json:"voice"`
	Speed     float64 `json:"speed"`
	Text      string  `json:"text"` // what to say, with {time}, {weather}, {station}
	City      string  `json:"city"` // the first of Cities, the only one up to 1.6.0
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Cities    []Place `gorm:"serializer:json;type:jsonb" json:"cities"` // the weather of each, one after the other
	IsEnabled bool    `json:"is_enabled"`

	Feeds     []string `gorm:"serializer:json;type:jsonb" json:"feeds"` // where {news} comes from: RSS or Atom
	NewsCount int      `json:"news_count"`                              // headlines
	NewsMore  bool     `json:"news_more"`                               // the first lines of each too, not only the title
	IntroID   *uint    `json:"intro_id"`                                // a jingle before the voice
	BedID     *uint    `json:"bed_id"`                                  // music under the voice
}

type Place struct {
	Name string  `json:"name"`
	Full string  `json:"full"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

func (n *Announcement) AfterFind(*gorm.DB) error {
	if len(n.Cities) == 0 && n.City != "" {
		n.Cities = []Place{{Name: n.City, Lat: n.Lat, Lon: n.Lon}}
	}
	return nil
}

// Pad is a button of the studio that plays a jingle or an effect over everything else.
type Pad struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"station_id"`
	MediaID   uint    `gorm:"index" json:"media_id"`
	Label     string  `json:"label"` // empty: the title of the track
	Color     string  `json:"color"`
	Mode      string  `json:"mode"` // once, loop (until it is pressed again) or hold (while it is pressed)
	Volume    float64 `json:"volume"`
	Duck      bool    `json:"duck"` // lowers the music while it plays
	Midi      int     `json:"midi"` // of a controller: 1 to 128 its keys, then its other buttons. 0 without
	Position  int     `json:"position"`
	Media     *Media  `gorm:"constraint:OnDelete:CASCADE" json:"-"`
}

type StudioMessage struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	Name      string    `json:"name"`
	Text      string    `json:"text"`
	IsRead    bool      `json:"is_read"`
	IPHash    string    `json:"-"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`

	Length  float64    `json:"length"`  // seconds, when it is a recorded voice
	Writing bool       `json:"writing"` // the server is writing down what it says
	AiredAt *time.Time `json:"aired_at"`
}
