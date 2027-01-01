package model

import "time"

// Automation does something by itself when something happens.
type Automation struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Name      string `json:"name"`
	IsEnabled bool   `json:"is_enabled"`
	When      string `gorm:"column:trigger" json:"when"`

	Listeners int   `json:"listeners"`         // for "listeners": this many, or more
	Clock     int   `json:"clock" file:"time"` // for "clock": HHMM
	Days      []int `gorm:"serializer:json;type:jsonb" json:"days" file:"day"`
	Pause     int   `json:"pause"` // minutes that must pass before it runs again

	Then      []AutoStep `gorm:"serializer:json;type:jsonb" json:"then"`
	LastRun   *time.Time `json:"last_run"`
	LastError string     `json:"last_error" file:"-"`
}

// AutoStep is one of the things an automation does, in order.
type AutoStep struct {
	Do   string `json:"do"`
	ID   uint   `json:"id" file:"step"` // of what it acts on
	Text string `json:"text"`           // to write
	Next bool   `json:"next"`           // after the track, not over it
	Wait int    `json:"wait"`           // seconds, for "wait"
}

// Alarm wakes a listener up with the radio.
type Alarm struct {
	ID        uint   `gorm:"primaryKey"`
	StationID uint   `gorm:"index"`
	Endpoint  string `gorm:"index"`
	Key       string
	Auth      string
	Locale    string
	Clock     int   // HHMM
	Days      []int `gorm:"serializer:json;type:jsonb"` // empty: once
	Timezone  string
	Rang      *time.Time
	CreatedAt time.Time
}
