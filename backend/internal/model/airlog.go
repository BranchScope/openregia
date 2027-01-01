package model

import "time"

// AirLog is how the station keeps what goes on air, day and night. Nobody but who has the permission can hear it.
type AirLog struct {
	On        bool   `json:"on"`
	Format    string `json:"format"` // opus, mp3
	Kbps      int    `json:"kbps"`
	Days      int    `json:"days"`
	StorageID uint   `json:"storage_id" file:"-"` // 0: where the recordings of the shows are
}

// AirPart is a file of that record: an hour, or less when it began or stopped in the middle.
type AirPart struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index:air_when,priority:1" json:"-"`
	Begins    time.Time `gorm:"index:air_when,priority:2" json:"begins"`
	Ends      time.Time `json:"ends"`
	StorageID uint      `json:"-"`
	Path      string    `json:"-"` // in the storage. Empty: it is still on this server
	File      string    `json:"-"`
	Size      int64     `json:"size"`
	Open      bool      `json:"-"`                                       // it is being written
	Holes     []AirHole `gorm:"serializer:json;type:jsonb" json:"holes"` // silence in the place of what was not recorded
}

// AirHole is a time of which there is no sound.
type AirHole struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}
