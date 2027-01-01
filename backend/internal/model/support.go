package model

import "time"

// SupportPlan is what who gives something receives from the station: an address of their own, for some days.
type SupportPlan struct {
	ID         uint   `gorm:"primaryKey" json:"-"`
	StationID  uint   `gorm:"uniqueIndex" json:"-"`
	IsEnabled  bool   `json:"is_enabled"`
	Least      int64  `json:"least"` // cents. A smaller gift gives nothing
	Currency   string `json:"currency"`
	Days       int    `json:"days"`
	NoAds      bool   `json:"no_ads"`
	PlaylistID uint   `json:"playlist_id"` // the music they hear in the place of an ad. 0: any of the station
	Places     int    `json:"places"`      // one address in more places than this at once, and the station is told
}

// Supporter is somebody who gave, with their address. Gifts of the same person make it last longer.
type Supporter struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"-"`
	Name      string     `json:"name"`
	Email     string     `json:"email"` // empty: nobody knows
	Code      string     `gorm:"serializer:secret" json:"code"`
	Hash      string     `gorm:"uniqueIndex" json:"-"`
	Until     *time.Time `json:"until"` // nil: for good
	IsOff     bool       `json:"is_off"`
	Most      int        `json:"most"`       // places at once, since somebody of the station looked at it
	CrowdAt   *time.Time `json:"crowd_at"`   // when they were too many
	SeenAt    *time.Time `json:"seen_at"`    // the last time it was used
	MailedAt  *time.Time `json:"mailed_at"`  // when the address left for them
	MailError string     `json:"mail_error"` // why it did not
	CreatedAt time.Time  `json:"created_at"`
	Gifts     int64      `gorm:"-" json:"gifts"`
}

// InsteadPlay is the piece of a track heard by who supports the station while the others heard an ad: the societies that collect
// for the authors count it too. It is not in the history, because it was not the program of everybody.
type InsteadPlay struct {
	ID        uint      `gorm:"primaryKey"`
	StationID uint      `gorm:"index:idx_instead,priority:1"`
	StartedAt time.Time `gorm:"index:idx_instead,priority:2"`
	MediaID   uint      `gorm:"index"`
	Title     string
	Artist    string
	Album     string
	Seconds   float64
	Listeners int
}
