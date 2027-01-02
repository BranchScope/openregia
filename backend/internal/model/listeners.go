package model

import "time"

type Listener struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index:idx_lst,priority:1" json:"station_id"`
	Mount     string     `json:"mount"`
	Kind      string     `json:"kind"` // stream, hls
	IP        string     `json:"ip"`
	Hash      string     `gorm:"index" json:"hash"`
	UserAgent string     `json:"user_agent"`
	Client    string     `json:"client"`
	OS        string     `json:"os"`
	Device    string     `json:"device"` // desktop, mobile, bot, other
	Country   string     `json:"country"`
	Region    string     `json:"region"`
	City      string     `json:"city"`
	Lat       float64    `json:"lat"`
	Lon       float64    `json:"lon"`
	StartedAt time.Time  `gorm:"index:idx_lst,priority:2" json:"started_at"`
	EndedAt   *time.Time `gorm:"index" json:"ended_at"`
	Bytes     int64      `json:"bytes"`
	NoAds     bool       `gorm:"default:false" json:"no_ads"` // they hear music in the place of the ads
	Seconds   float64    `gorm:"-" json:"seconds"`
}

type Analytics struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	StationID uint      `gorm:"uniqueIndex:idx_an,priority:1" json:"station_id"` // 0 = all
	Period    string    `gorm:"uniqueIndex:idx_an,priority:2" json:"period"`     // hour, day
	Moment    time.Time `gorm:"uniqueIndex:idx_an,priority:3" json:"moment"`
	Min       int       `json:"min"`
	Max       int       `json:"max"`
	Avg       float64   `json:"avg"`
	Unique    int       `gorm:"column:unique_listeners" json:"unique"`
	Samples   int       `json:"-"`
}

// ListenerDay is a day of a station that is over, with its listens already put together: see core/days.go. It can be made again from them.
type ListenerDay struct {
	StationID uint      `gorm:"primaryKey;autoIncrement:false"`
	Start     time.Time `gorm:"primaryKey"`
	Stop      time.Time
	Seconds   float64
	People    []byte // who listened, each once
	Parts     []byte // where they are and with what they listen
	Spans     []byte // when each one came and how long they stayed
}
