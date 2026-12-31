package model

import "time"

// Vital is how the server did during five minutes.
type Vital struct {
	Moment  time.Time `gorm:"primaryKey" json:"moment"`
	Samples int       `json:"-"`
	CPU     float64   `json:"cpu"`        // percent of the whole processor, on average
	CPUMax  float64   `json:"cpu_max"`    // the busiest ten seconds
	Stolen  float64   `json:"stolen"`     // percent of the processor that the provider gave to somebody else while it was needed here
	Memory  float64   `json:"memory"`     // percent
	Late    int64     `json:"late"`       // frames of the video that were skipped
	Holes   int64     `json:"holes"`      // times the sound of a station stopped for a second or more
	Silent  float64   `json:"silent"`     // how long, in seconds
	Dropped int64     `json:"dropped"`    // listeners whose connection could not keep up
	Stuck   float64   `gorm:"-" json:"-"` // how long somebody waited for the disk, in seconds: only to explain a hole
}
