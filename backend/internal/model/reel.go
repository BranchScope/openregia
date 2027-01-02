package model

import "time"

// Reel is a piece made at the editing desk: voices, music and effects on several tracks. What is heard of each file, where and how
// loud is written here; the files are never touched. See core/reel.go.
type Reel struct {
	ID        uint        `gorm:"primaryKey" json:"id"`
	StationID uint        `gorm:"index" json:"station_id"`
	By        string      `json:"by"` // who began it
	Title     string      `json:"title"`
	Tracks    []ReelTrack `gorm:"serializer:json;type:jsonb" json:"tracks"`
	Rev       int         `json:"rev"` // it grows with each change: two people at the same desk do not overwrite each other

	State     string    `json:"state"` // of the finished piece: empty, waiting, making, ready, failed
	Goal      string    `json:"goal"`  // where it goes: library or episode
	Progress  int       `json:"progress"`
	Error     string    `json:"error"`
	Changed   bool      `json:"changed"`    // after it was made
	Length    float64   `json:"length"`     // of the file
	MediaID   *uint     `json:"media_id"`   // the file, in the library
	PodcastID *uint     `json:"podcast_id"` // or in an episode
	EpisodeID *uint     `json:"episode_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ReelTrack holds clips that do not play together, unless they are put one over the other on purpose.
type ReelTrack struct {
	Key   string     `json:"key"`
	Name  string     `json:"name"`
	Kind  string     `json:"kind"`            // voice, music, effects
	Gain  float64    `json:"gain"`            // dB
	Mute  bool       `json:"mute,omitempty"`  // it is not in the finished piece either
	Under bool       `json:"under,omitempty"` // it goes down while there is a clip on a track of voices
	Clips []ReelClip `json:"clips"`
}

// ReelClip is a part of a file at its place. Times are in seconds.
type ReelClip struct {
	Key       string `json:"key"`
	MediaID   uint   `json:"media,omitempty"`     // a track of the library
	Recording uint   `json:"recording,omitempty"` // the recording of a show
	Sound     string `json:"sound,omitempty"`     // a file of the desk: recorded there, or brought from a device
	Title     string `json:"title"`

	At     float64     `json:"at"`             // where it begins in the piece
	From   float64     `json:"from"`           // where it begins in its file
	Length float64     `json:"length"`         // how much of it is heard
	Level  float64     `json:"level"`          // dB that bring the whole file to the loudness of the station
	Gain   float64     `json:"gain,omitempty"` // dB more, by whoever edits
	In     float64     `json:"in,omitempty"`   // it comes up in this time
	Out    float64     `json:"out,omitempty"`  // and goes down in this
	Line   []ReelPoint `json:"line,omitempty"` // the volume, moment by moment
}

// ReelPoint is a point of the volume line. It is tied to the file, so that it stays where the sound is when the clip is cut.
type ReelPoint struct {
	T float64 `json:"t"` // second of the file
	V float64 `json:"v"` // 1: as it is
}

// Music tells whether something in it comes from the library: there may be rights on it.
func (r *Reel) Music() bool {
	for _, t := range r.Tracks {
		for _, c := range t.Clips {
			if c.MediaID != 0 && !t.Mute {
				return true
			}
		}
	}
	return false
}

// Uses tells whether a sound of the desk is heard in it.
func (r *Reel) Uses(sound string) bool {
	for _, t := range r.Tracks {
		for _, c := range t.Clips {
			if c.Sound == sound {
				return true
			}
		}
	}
	return false
}
