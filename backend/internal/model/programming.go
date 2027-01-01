package model

import "time"

// Rotation is how often music plays while it gets older: in each group so many times a day, for so many weeks. Whoever has
// been through them all is a classic, and takes its turn with the other classics.
type Rotation struct {
	Enabled bool            `json:"enabled"`
	Style   string          `json:"style"`  // which of the ready ones it is, empty when somebody changed the numbers
	Groups  []RotationGroup `json:"groups"` // from the newest. The classics are not here: they have no numbers
	From    *time.Time      `json:"from"`   // what was in the library before is a classic. nil: each track counts from the day it arrived
}

type RotationGroup struct {
	Name   string `json:"name"` // empty: see core.groupName
	Weeks  int    `json:"weeks"`
	PerDay int    `json:"per_day"`
}

// RotationDate is for the tracks that somebody put in another group: the day they count from.
type RotationDate struct {
	ID        uint      `gorm:"primaryKey"`
	StationID uint      `gorm:"uniqueIndex:idx_rotation_date,priority:1"`
	MediaID   uint      `gorm:"uniqueIndex:idx_rotation_date,priority:2;index"`
	Since     time.Time `gorm:"not null"`
	Media     *Media    `gorm:"constraint:OnDelete:CASCADE"`
}

// EnergyCurve is how charged the music has to be, hour by hour: from 0, the calmest tracks of the library, to 100.
type EnergyCurve struct {
	Enabled bool    `json:"enabled"`
	Days    [][]int `json:"days"` // seven, from Monday, of 24 hours
}

// MediaEnergy is how charged a track sounds, from 0 to 100. Below zero nobody could tell.
type MediaEnergy struct {
	MediaID uint    `gorm:"primaryKey;autoIncrement:false"`
	Energy  float64 `gorm:"not null"`
	Media   *Media  `gorm:"constraint:OnDelete:CASCADE"`
}

// Passage is how somebody wants a track to go into another one. The times are in seconds of their files.
type Passage struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"uniqueIndex:idx_passage,priority:1" json:"station_id"`
	FromID    uint      `gorm:"uniqueIndex:idx_passage,priority:2;index" json:"from_id"`
	ToID      uint      `gorm:"uniqueIndex:idx_passage,priority:3;index" json:"to_id"`
	Out       float64   `json:"out"`  // where the first one ends
	In        float64   `json:"in"`   // where the second one starts
	Long      float64   `json:"long"` // how long they play together. 0: one after the other
	CreatedAt time.Time `json:"created_at"`
	From      *Media    `gorm:"foreignKey:FromID;constraint:OnDelete:CASCADE" json:"-"`
	To        *Media    `gorm:"foreignKey:ToID;constraint:OnDelete:CASCADE" json:"-"`
}
