package model

// Jingle is how a jingle is made: what it says, who says it, and what is around the voice. The sound is a track of the library like
// the others, and it is always the same one: made again, it stays in its playlists and on its buttons.
type Jingle struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"station_id"`
	Name      string  `json:"name"`
	Text      string  `json:"text"` // with {tagline} and {station}
	Voice     string  `json:"voice"`
	Speed     float64 `json:"speed"`
	BedID     *uint   `json:"bed_id"`   // music under the voice
	BedFrom   float64 `json:"bed_from"` // the second it starts from
	Tone      string  `json:"tone"`     // how the voice sounds: see audio.Tones
	Effect    string  `json:"effect"`   // a sound before or after it: see audio.Effects
	Said      string  `json:"-"`        // what it says: different from now when the tagline has changed
	MediaID   *uint   `gorm:"index" json:"media_id"`
	Media     *Media  `gorm:"constraint:OnDelete:SET NULL" json:"-"` // empty when somebody deleted the track

	Words string       `gorm:"-" json:"words"` // what it says
	Next  string       `gorm:"-" json:"next"`  // what it would say if it was made again: empty when it is the same
	Old   bool         `gorm:"-" json:"old"`   // it would say something else
	Track *JingleTrack `gorm:"-" json:"track"`
}

// JingleTrack is what the page shows of the sound.
type JingleTrack struct {
	Title     string        `json:"title"`
	Path      string        `json:"path"`
	Length    float64       `json:"length"`
	Mtime     int64         `json:"mtime"` // it changes when the jingle is made again
	Playlists []PlaylistRef `json:"playlists"`
	Pads      int           `json:"pads"` // buttons of the Studio
}
