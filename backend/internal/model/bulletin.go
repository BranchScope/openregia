package model

import "time"

// BulletinPlan is the letter that a station writes every week to who asked for it.
type BulletinPlan struct {
	ID        uint     `gorm:"primaryKey" json:"-"`
	StationID uint     `gorm:"uniqueIndex" json:"-"`
	IsEnabled bool     `json:"is_enabled"`
	Day       int      `json:"day"`                                     // 1=Monday … 7=Sunday
	Hour      int      `json:"hour"`                                    // of the station
	Auto      bool     `json:"auto"`                                    // it leaves without a yes
	Parts     []string `gorm:"serializer:json;type:jsonb" json:"parts"` // what is in it
	Words     string   `json:"words"`                                   // how every letter begins
	Pace      int      `json:"pace"`                                    // mails in a minute
}

// BulletinIssue is the letter of one week.
type BulletinIssue struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	StationID uint           `gorm:"uniqueIndex:idx_bulletin_issue,priority:1" json:"-"`
	Day       string         `gorm:"uniqueIndex:idx_bulletin_issue,priority:2" json:"day"` // when it leaves, YYYY-MM-DD
	DueAt     time.Time      `json:"due_at"`
	State     string         `gorm:"index" json:"state"` // draft, ready, sending, sent, skipped
	Title     string         `json:"title"`
	Words     string         `json:"words"`
	Parts     []BulletinPart `gorm:"serializer:json;type:jsonb" json:"parts"`
	Edited    bool           `json:"edited"`
	StartedAt *time.Time     `json:"started_at"`
	SentAt    *time.Time     `json:"sent_at"` // to the last one
	Sent      int            `json:"sent"`
	Failed    int            `json:"failed"`
	Error     string         `json:"error"` // why nothing leaves
	CreatedAt time.Time      `json:"created_at"`
}

// BulletinPart is a piece of a letter: the chart, the episodes, the shows, the events.
type BulletinPart struct {
	Kind  string         `json:"kind"`
	Title string         `json:"title"`
	Items []BulletinItem `json:"items"`
	Link  string         `json:"link"` // a path of the station
	Open  string         `json:"open"` // what the link says
}

type BulletinItem struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Link  string `json:"link"`
}

// BulletinReader is somebody who asked for the letter. Who goes away is deleted, not turned off.
type BulletinReader struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	StationID   uint       `gorm:"uniqueIndex:idx_bulletin_reader,priority:1" json:"-"`
	Email       string     `gorm:"uniqueIndex:idx_bulletin_reader,priority:2" json:"email"` // lower case
	State       string     `json:"state"`                                                   // waiting: not confirmed yet; on; aside: the address does not work
	Key         string     `gorm:"serializer:secret" json:"-"`                              // of their own link, to confirm and to stop
	Hash        string     `gorm:"index" json:"-"`
	AskedAt     time.Time  `json:"asked_at"` // the last time
	Asked       int        `json:"-"`        // messages to confirm that were sent
	ConfirmedAt *time.Time `json:"confirmed_at"`
	LastIssue   uint       `json:"-"`
	Fails       int        `json:"fails"` // one after the other
	RetryAt     *time.Time `json:"-"`
	Error       string     `json:"error"`
}
