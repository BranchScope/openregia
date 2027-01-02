package model

import "time"

// ShopPlace is a place where the radio plays by itself on a tablet: a shop, a bar, a waiting room. Its link is all the tablet has.
type ShopPlace struct {
	ID        uint        `gorm:"primaryKey" json:"id"`
	StationID uint        `gorm:"index" json:"-"`
	Name      string      `json:"name"`
	Hours     []ShopHours `gorm:"serializer:json;type:jsonb" json:"hours"` // when it plays. None: always
	Silent    int         `json:"silent"`                                  // minutes without sound before the station is told. 0: never
	Key       string      `gorm:"serializer:secret" json:"-" file:"-"`
	Hash      string      `gorm:"index" json:"-" file:"-"` // of the key, to find it
	SeenAt    *time.Time  `json:"seen_at" file:"-"`
	PlayedAt  *time.Time  `json:"played_at" file:"-"`
	ToldAt    *time.Time  `json:"-" file:"-"` // since when it is silent, once the station knows

	Link string `gorm:"-" json:"link" file:"-"`
	Now  any    `gorm:"-" json:"now" file:"-"` // see core.ShopNow
}

// ShopHours is a stretch of the week, in the time zone of the station. An end before the beginning is of the day after.
type ShopHours struct {
	Days []int `json:"days" file:"day"` // none: all of them
	From int   `json:"from" file:"time"`
	To   int   `json:"to" file:"time"`
}

// ShopSay is said in some places and nowhere else: their page lowers the radio and says it over it.
type ShopSay struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"-"`
	Name      string  `json:"name"`
	IsEnabled bool    `json:"is_enabled"`
	Places    []uint  `gorm:"serializer:json;type:jsonb" json:"places" file:"place"` // none: all of them
	What      string  `json:"what"`                                                  // text, track, announcement
	Text      string  `json:"text"`                                                  // with {time}, {day}, {station} and {place}
	Voice     string  `json:"voice"`
	Speed     float64 `json:"speed"`
	MediaID   *uint   `json:"media_id" file:"track"`
	SaysID    *uint   `json:"says_id" file:"announcement"` // one of the announcements of the station
	Days      []int   `gorm:"serializer:json;type:jsonb" json:"days" file:"day"`
	At        []int   `gorm:"serializer:json;type:jsonb" json:"at" file:"time"` // HHMM. None: every so many minutes
	Every     int     `json:"every"`
	From      int     `json:"from" gorm:"column:from_time" file:"time"` // the same as the end: all day
	To        int     `json:"to" gorm:"column:to_time" file:"time"`
}
