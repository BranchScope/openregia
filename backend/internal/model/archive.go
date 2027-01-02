package model

import "time"

// OpenArchive is the public page with what the station wants to be heard of its past. See core/openarchive.go.
type OpenArchive struct {
	On    bool   `json:"on"`
	Intro string `json:"intro"`
}

// ArchiveItem is something of the memory that the station has chosen for that page: a piece of an old tape or a live show. Its sound is
// a copy of its own, without what was left out: it stays when the recording goes.
type ArchiveItem struct {
	ID        uint             `gorm:"primaryKey" json:"id"`
	StationID uint             `gorm:"index" json:"-"`
	EntryID   uint             `gorm:"uniqueIndex" json:"entry"` // of the memory
	Title     string           `json:"title"`
	Day       string           `json:"day"` // 1987-05-03, 1987-05 or 1987
	Story     string           `json:"story"`
	People    []string         `gorm:"serializer:json;type:jsonb" json:"people"` // the names everybody reads
	Pictures  []ArchivePicture `gorm:"serializer:json;type:jsonb" json:"pictures"`
	Stretches []Stretch        `gorm:"serializer:json;type:jsonb" json:"stretches"` // what is left out
	Public    bool             `json:"public"`
	State     string           `gorm:"index" json:"state"` // look: where the music is, make: the sound to make, ready, error
	Error     string           `json:"error"`
	Of        string           `json:"-"`          // the stretch of sound the stretches were found in
	Made      string           `json:"-"`          // what the sound was made from
	Path      string           `json:"-"`          // where it is, with the recordings of the station
	Size      int64            `json:"size"`       //
	Length    float64          `json:"length"`     //
	LeftOut   float64          `json:"left_out"`   // seconds of music that are not in it
	CreatedAt time.Time        `json:"created_at"` //
	MadeAt    int64            `json:"made_at"`    // for the browsers: another sound has another address
}

// ArchivePicture is a photograph of then, with what it shows.
type ArchivePicture struct {
	ID      string `json:"id"`
	Caption string `json:"caption"`
}

// Stretch is something that is not for everybody: music, both (somebody talks over it), song (a track that was played, by its title)
// or hand (the station does not want it). Seconds are those of the piece.
type Stretch struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Kind string  `json:"kind"`
	Name string  `json:"name,omitempty"` // of the track
	Keep bool    `json:"keep"`           // the station leaves it in
}

// ArchiveAsk is somebody who wants to be taken out of it.
type ArchiveAsk struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"-"`
	ItemID    uint       `gorm:"index" json:"item"`
	Title     string     `json:"title"` // of the piece, for when it is not there any more
	Name      string     `json:"name"`
	Contact   string     `json:"contact"`
	Text      string     `json:"text"`
	CreatedAt time.Time  `json:"created_at"`
	DoneAt    *time.Time `gorm:"index" json:"done_at"`
	DoneBy    string     `json:"done_by"`
	Took      bool       `json:"took"` // it was taken away
}
