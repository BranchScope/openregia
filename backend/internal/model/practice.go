package model

import "time"

// Practice is a show that nobody heard. It is only of who made it, and of who teaches.
type Practice struct {
	ID        uint            `gorm:"primaryKey" json:"id"`
	StationID uint            `gorm:"index" json:"station_id"`
	UserID    uint            `gorm:"index" json:"user_id"`
	Name      string          `json:"name"`               // of who made it
	State     string          `gorm:"index" json:"state"` // measuring, ready or failed
	Length    float64         `json:"length"`
	Tracks    []PracticeTrack `gorm:"serializer:json;type:jsonb" json:"tracks"`
	Report    *PracticeReport `gorm:"serializer:json;type:jsonb" json:"report"`
	Note      string          `json:"note"` // from who teaches
	NoteBy    string          `json:"note_by"`
	CreatedAt time.Time       `gorm:"index" json:"created_at"`
}

// PracticeTrack is a track that could be heard, in seconds of the practice. At is where the track was when it began to be heard.
type PracticeTrack struct {
	MediaID uint    `json:"media_id"` // 0: a file of the computer of the DJ
	Title   string  `json:"title"`
	Artist  string  `json:"artist"`
	From    float64 `json:"from"`
	To      float64 `json:"to"`
	At      float64 `json:"at"`
}

// PracticeReport is what was found in the sound.
type PracticeReport struct {
	Talk    float64         `json:"talk"`    // seconds
	Voice   float64         `json:"voice"`   // how loud it was, in dBFS. 0 without a voice
	Voices  []int           `json:"voices"`  // how loud the voice was, and the rest, from 0 to 100: for the picture
	Music   []int           `json:"music"`   //
	Unknown int             `json:"unknown"` // tracks nobody knows where the singing starts in
	Points  []PracticePoint `json:"points"`
}

// PracticePoint is something to listen to again.
type PracticePoint struct {
	Kind  string  `json:"kind"` // low, loud, covered (by the music), sung (over the singing), silence; and just, when the voice ended right before the singing
	At    float64 `json:"at"`
	For   float64 `json:"for"`
	DB    float64 `json:"db"`
	Title string  `json:"title"`
}
