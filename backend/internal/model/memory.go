package model

import "time"

// MemoryEntry is a live show, an episode or a piece of an old tape as the station remembers it, also after the recording is gone. See core/memory.go.
type MemoryEntry struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"uniqueIndex:idx_memory_of,priority:1" json:"-"`
	SessionID uint      `gorm:"uniqueIndex:idx_memory_of,priority:2" json:"session"` // one of the three
	EpisodeID uint      `gorm:"uniqueIndex:idx_memory_of,priority:3" json:"episode"`
	PieceID   uint      `gorm:"uniqueIndex:idx_memory_of,priority:4;not null;default:0" json:"piece"` // of an old tape
	At        time.Time `gorm:"index" json:"at"`
	Length    float64   `json:"length"`
	Title     string    `json:"title"` // written by hand. Empty: that of the episode, or who was there
	Subjects  []string  `gorm:"serializer:json;type:jsonb" json:"subjects"`
	Summary   string    `json:"summary"`
	Music     []string  `gorm:"serializer:json;type:jsonb" json:"music"`
	ByHand    bool      `json:"by_hand"` // the subjects were written by a person: the words don't change them
	Hidden    bool      `json:"-"`

	WordsAt *time.Time `json:"-"` // of the words the subjects come from
	MusicIn bool       `json:"-"` // the tracks have been looked for
}

// MemoryPerson is somebody who came to the microphone. The page is of the station only, until both the station and the person want it public.
type MemoryPerson struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"-"`
	StreamerID *uint      `gorm:"index" json:"streamer_id"` // one of the DJs
	Name       string     `json:"name"`
	Others     []string   `gorm:"serializer:json;type:jsonb" json:"others"` // the other names they used
	Notes      string     `json:"notes"`                                    // never public
	Bio        string     `json:"bio"`
	Link       string     `json:"link"`
	ArtAt      int64      `json:"art_at"`
	Public     bool       `json:"public"`     // the station wants it
	PersonYes  *time.Time `json:"person_yes"` // and they do
	PersonNo   *time.Time `json:"person_no"`
	Code       string     `gorm:"index" json:"-"` // the hash of what opens their own page
	CreatedAt  time.Time  `json:"created_at"`
}

// MemoryVisit says that somebody was there. Gone, or without a person: it was taken away, and it does not come back by itself.
type MemoryVisit struct {
	ID        uint `gorm:"primaryKey" json:"id"`
	StationID uint `gorm:"index" json:"-"`
	EntryID   uint `gorm:"index" json:"entry_id"`
	PersonID  uint `gorm:"index" json:"person_id"`
	ConsentID uint `gorm:"index" json:"-"` // the answer that says it
	Host      bool `json:"host"`
	Gone      bool `json:"-"`
}
