package model

import "time"

// SubmitConfig is the mail from the artists: a page where people who make music send a track of theirs to the station.
type SubmitConfig struct {
	On       bool              `json:"on"`
	Words    string            `json:"words"`                       // what the station looks for, above the form
	Terms    map[string]string `json:"terms"`                       // its own statement about the rights, by language. Without, there is a usual one
	MostMB   int               `json:"most_mb"`                     // the largest file. 0: the usual
	Playlist uint              `json:"playlist_id" file:"playlist"` // where a yes puts the track too. 0: only in the music
	Quiet    bool              `json:"quiet"`                       // the answer stays on their page, without an email
}

// Submission is a track that an artist sent, with what they stated about it. What plays knows nothing of it until somebody says yes.
type Submission struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"-"`
	State      string     `gorm:"index" json:"state"` // checking, bad, draft (uploaded and not sent yet), waiting, yes, no
	Problem    string     `json:"-"`                  // why the file was refused
	CreatedAt  time.Time  `json:"created_at"`
	SentAt     *time.Time `json:"sent_at"`
	Title      string     `json:"title"`
	Artist     string     `json:"artist"`
	Owner      string     `json:"owner"` // who owns the rights
	Email      string     `json:"email"`
	ISRC       string     `json:"isrc"`
	Link       string     `json:"link"`
	Note       string     `json:"note"`
	Terms      string     `json:"terms"` // the statement, as they had it before them when they accepted it
	Locale     string     `json:"locale"`
	Kind       string     `json:"kind"` // wav, flac, mp3: what arrived
	Kbps       int        `json:"kbps"`
	Rate       int        `json:"rate"`
	Bits       int        `json:"bits"`
	Length     float64    `json:"length"`
	Size       int64      `json:"-"` // on our disk
	Sum        string     `gorm:"index" json:"-"`
	IPHash     string     `json:"-"`
	Code       string     `gorm:"index" json:"-"`                        // the hash of what opens it to who sent it
	Blocked    bool       `gorm:"not null;default:false" json:"blocked"` // nothing more from them
	Answer     string     `json:"answer"`
	AnsweredAt *time.Time `json:"answered_at"`
	AnsweredBy string     `json:"answered_by"`
	MailedAt   *time.Time `json:"mailed_at"`
	MediaID    uint       `json:"media_id"`

	There bool `gorm:"-" json:"there"` // the sound can still be heard
}
