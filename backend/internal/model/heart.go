package model

import "time"

// HeartList is the tracks somebody wants to find again. There is no name on it: whoever has its key opens it. Only the hash
// of the key is kept, so nobody who reads the database can open a list.
type HeartList struct {
	ID        uint   `gorm:"primaryKey"`
	StationID uint   `gorm:"index"`
	KeyHash   string `gorm:"uniqueIndex"`
	CreatedAt time.Time
	OpenedAt  time.Time `gorm:"index"`
}

// Heart is a track in a list. Title and artist are here because the track may leave the library, and never was in it when a DJ played it.
type Heart struct {
	ListID    uint       `gorm:"primaryKey;autoIncrement:false"`
	SongID    string     `gorm:"primaryKey;index:idx_heart,priority:2"`
	StationID uint       `gorm:"index:idx_heart,priority:1"`
	Title     string     `gorm:"not null"`
	Artist    string     `gorm:"not null"`
	CreatedAt time.Time  `gorm:"not null"`
	List      *HeartList `gorm:"constraint:OnDelete:CASCADE"`
}
