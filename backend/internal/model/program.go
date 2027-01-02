package model

import (
	"math"
	"slices"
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
	Days      []int     `gorm:"serializer:json;type:jsonb" json:"days" file:"day"` // 1=Monday … 7=Sunday, empty: every day
	StartTime int       `json:"start_time" file:"time"`                            // HHMM. The same as the end: all day
	EndTime   int       `json:"end_time" file:"time"`
	PerDay    int       `json:"per_day"`
	Spots     []uint    `gorm:"serializer:json;type:jsonb" json:"spots" file:"track"` // media, one after the other
	Notes     string    `json:"notes" file:"-"`
	IsEnabled bool      `json:"is_enabled"`
	CreatedAt time.Time `json:"created_at"`

	Versions []CampaignVersion `gorm:"serializer:json;type:jsonb" json:"versions"` // what who listens from some places hears in its place

	Today int            `gorm:"-" json:"today"` // plays
	Total int            `gorm:"-" json:"total"`
	Files []CampaignSpot `gorm:"-" json:"files"`
}

// CampaignVersion is the ad of an area.
type CampaignVersion struct {
	Name      string         `json:"name"` // the area, or who pays for it
	Places    []Place        `json:"places"`
	Km        int            `json:"km"` // around each place
	Countries []string       `json:"countries"`
	Spots     []uint         `json:"spots" file:"track"`
	Files     []CampaignSpot `json:"files,omitempty" file:"-"`
}

// Spot is where somebody listens from, as far as it is known.
type Spot struct {
	Country  string
	Lat, Lon float64
}

// VersionFor is the version for who listens from a place: the nearest of those around a city, or else the one of the country. Below
// zero: none.
func (c *Campaign) VersionFor(s Spot) int {
	best, far := -1, math.Inf(1)
	if s.Lat != 0 || s.Lon != 0 {
		for i, v := range c.Versions {
			for _, p := range v.Places {
				if d := p.Distance(s.Lat, s.Lon); d <= float64(v.Km) && d < far {
					best, far = i, d
				}
			}
		}
	}
	if best < 0 && s.Country != "" {
		best = slices.IndexFunc(c.Versions, func(v CampaignVersion) bool { return slices.Contains(v.Countries, s.Country) })
	}
	return best
}

// Distance is in kilometers, as the crow flies.
func (p Place) Distance(lat, lon float64) float64 {
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	a := math.Pow(math.Sin(rad(lat-p.Lat)/2), 2) + math.Cos(rad(p.Lat))*math.Cos(rad(lat))*math.Pow(math.Sin(rad(lon-p.Lon)/2), 2)
	return 2 * 6371 * math.Asin(math.Min(1, math.Sqrt(a)))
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
	Days      []int   `gorm:"serializer:json;type:jsonb" json:"days" file:"day"`
	StartTime int     `json:"start_time" file:"time"` // HHMM. The same as the end: all day
	EndTime   int     `json:"end_time" file:"time"`
	Voice     string  `json:"voice"`
	Speed     float64 `json:"speed"`
	Text      string  `json:"text"`          // what to say, with {time}, {weather}, {station}
	City      string  `json:"city" file:"-"` // the first of Cities, the only one up to 1.6.0
	Lat       float64 `json:"lat" file:"-"`
	Lon       float64 `json:"lon" file:"-"`
	Cities    []Place `gorm:"serializer:json;type:jsonb" json:"cities"` // the weather of each, one after the other
	IsEnabled bool    `json:"is_enabled"`

	Feeds     []string `gorm:"serializer:json;type:jsonb" json:"feeds" file:"url"` // where {news} comes from: RSS or Atom
	NewsCount int      `json:"news_count"`                                         // headlines
	NewsMore  bool     `json:"news_more"`                                          // the first lines of each too, not only the title
	IntroID   *uint    `json:"intro_id" file:"track"`                              // a jingle before the voice
	BedID     *uint    `json:"bed_id" file:"track"`                                // music under the voice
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
	MediaID   uint    `gorm:"index" json:"media_id" file:"track"`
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

	Length  float64    `json:"length"`                               // seconds, when it is a recorded voice
	Writing bool       `json:"writing"`                              // the server is writing down what it says
	Marked  bool       `gorm:"not null;default:false" json:"marked"` // for who comes next
	AiredAt *time.Time `json:"aired_at"`
}
