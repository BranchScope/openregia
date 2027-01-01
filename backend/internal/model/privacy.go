package model

import "time"

// Privacy is the privacy notice of a station: what only the station can write, and what it has already read. The rest is written from
// what is turned on: see core/notice.go.
type Privacy struct {
	On      bool       `json:"on"` // everybody can read it
	Who     string     `json:"who"`
	Address string     `json:"address"`
	Email   string     `json:"email"`
	Officer string     `json:"officer"` // the data protection officer, for who has one
	Server  string     `json:"server"`  // whose it is, and in which country
	Code    string     `json:"code"`    // what the code added to the page does
	More    string     `json:"more"`
	Lang    string     `json:"lang"` // empty: the one of OpenRegia
	Read    []string   `json:"read"` // the parts that somebody of the station has read
	Sum     string     `json:"sum"`  // of the words there were at the last change
	At      *time.Time `json:"at"`   // the last change
}

// PersonCode is what somebody gives to the station to have their data found, without saying who they are: the connection they use and
// what their browser keeps. It is good for a month.
type PersonCode struct {
	ID        uint      `gorm:"primaryKey"`
	StationID uint      `gorm:"index"`
	Hash      string    `gorm:"uniqueIndex"` // of the code
	Data      string    `gorm:"serializer:secret"`
	ExpiresAt time.Time `gorm:"index"`
}
