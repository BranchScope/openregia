package model

import "time"

// Show is what people know as one program, whatever it is made of.
type Show struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	StationID   uint       `gorm:"index" json:"station_id"`
	Name        string     `json:"name"`
	Text        string     `json:"text"`
	Hosts       []string   `gorm:"serializer:json;type:jsonb" json:"hosts"`
	Playlists   []uint     `gorm:"serializer:json;type:jsonb" json:"playlists" file:"playlist"` // its times are those of these playlists
	Streamers   []uint     `gorm:"serializer:json;type:jsonb" json:"streamers" file:"dj"`       // and of these DJs
	PodcastID   *uint      `json:"podcast_id" file:"podcast"`
	AutoPublish bool       `json:"auto_publish"` // every new recording becomes an episode by itself
	Alerts      bool       `json:"alerts"`       // people can ask to know when it starts
	IsEnabled   bool       `json:"is_enabled"`
	ArtAt       int64      `json:"art_updated_at"`
	CreatedAt   time.Time  `json:"created_at"`
	AlertedAt   *time.Time `json:"-"`

	Announce     int        `json:"announce"` // minutes before the start when the integrations announce it: 0 the usual 30, -1 never
	AnnouncedFor *time.Time `json:"-"`        // the start already announced

	Seasons       []ShowSeason `gorm:"serializer:json;type:jsonb" json:"seasons"`              // between one and the next the show is on a break: see breaks.go
	BreakPlaylist uint         `json:"break_playlist" file:"playlist"`                         // what plays at its times meanwhile. 0: the usual music
	ReturnedFor   string       `json:"-" file:"-"`                                             // the beginning that whoever follows it knows about
	PlanB         *PlanB       `gorm:"serializer:json;type:jsonb" json:"-" file:"name=plan_b"` // when its host is not there. None: as for the whole station. See planb.go

	Art       string     `gorm:"-" json:"art"`
	Times     int        `gorm:"-" json:"times"` // in the next seven days
	Next      *time.Time `gorm:"-" json:"next"`
	Followers int64      `gorm:"-" json:"followers"`
	Break     *ShowBreak `gorm:"-" json:"break"` // now
}

// ShowSeason is a run of episodes with their own numbers. Not to be confused with Season, which people read as "special period".
type ShowSeason struct {
	Number int    `json:"number"`
	From   string `json:"from"`  // YYYY-MM-DD
	To     string `json:"to"`    // the last day. Empty: nobody knows yet
	First  int    `json:"first"` // the number of its first episode
}

// ShowBreak is a show that is not on air for a while.
type ShowBreak struct {
	From   *time.Time `json:"from"`   // nil: it has never begun
	Back   *time.Time `json:"back"`   // nil: to be decided
	Timed  bool       `json:"timed"`  // the hour counts too: it is its first time after the break
	Season int        `json:"season"` // the one that begins then
}

// PushSub is a browser that wants to know when some shows start. Nothing says whose it is.
type PushSub struct {
	ID        uint   `gorm:"primaryKey"`
	StationID uint   `gorm:"uniqueIndex:idx_push,priority:1"`
	Endpoint  string `gorm:"uniqueIndex:idx_push,priority:2"`
	Key       string
	Auth      string
	Shows     []uint `gorm:"serializer:json;type:jsonb"`
	Events    []uint `gorm:"serializer:json;type:jsonb"` // the ones to be reminded of
	Locale    string
	CreatedAt time.Time
}
