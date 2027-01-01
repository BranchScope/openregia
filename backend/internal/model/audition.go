package model

import "time"

// AuditionConfig is the listening test: people hear ten seconds of some tracks on the public page, and say whether they like them.
type AuditionConfig struct {
	Enabled bool `json:"enabled"`
}

// Audition is a track that is being tried.
type Audition struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	MediaID   uint       `gorm:"index" json:"media_id"`
	Media     *Media     `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Start     float64    `json:"start"`                           // the second the passage starts from
	Clip      string     `json:"-"`                               // name of the passage: another one each time it changes
	Sought    bool       `gorm:"not null;default:false" json:"-"` // the passage was looked for in the whole track, or chosen by somebody
	Open      bool       `json:"open"`                            // people can hear it and vote
	Choice    string     `json:"choice"`                          // what the station decided: in, out. Empty: nothing yet
	Yes       int        `json:"yes"`
	No        int        `json:"no"`
	CreatedAt time.Time  `json:"created_at"`
	ClosedAt  *time.Time `json:"closed_at"`

	Verdict string         `gorm:"-" json:"verdict"` // what can be said of these votes: few, yes, no, split
	Track   *AuditionTrack `gorm:"-" json:"track"`
}

// AuditionVote is one for each person and track. Who it is from is not known: only that it is not somebody who voted already.
type AuditionVote struct {
	AuditionID uint   `gorm:"primaryKey"`
	IPHash     string `gorm:"primaryKey"`
	Likes      bool
	CreatedAt  time.Time
	Audition   *Audition `gorm:"constraint:OnDelete:CASCADE"`
}

// AuditionTrack is what the page shows of it.
type AuditionTrack struct {
	Title     string        `json:"title"`
	Artist    string        `json:"artist"`
	Length    float64       `json:"length"`
	UniqueID  string        `json:"unique_id"`
	ArtAt     int64         `json:"art_updated_at"`
	Playlists []PlaylistRef `json:"playlists"` // it is in the rotation already
}
