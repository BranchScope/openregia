package model

import "time"

// Consent is what the guests are asked before they come in a live show. Coming in means going live: that is not a question.
type Consent struct {
	On    bool              `json:"on"`
	Uses  []string          `json:"uses"`  // asked one by one: replay, podcast, clips
	Texts map[string]string `json:"texts"` // the words of the station, by language. Without, there is a usual text
	Since *time.Time        `json:"since"` // when it was first turned on: before that there are no answers to look for
}

// GuestConsent is what a guest answered, with the text they had before them.
type GuestConsent struct {
	ID         uint                 `gorm:"primaryKey" json:"id"`
	StationID  uint                 `gorm:"index" json:"-"`
	CreatedAt  time.Time            `json:"created_at"`
	AnsweredAt *time.Time           `json:"answered_at"` // not yet, for who calls on the phone: the host asks them
	Name       string               `json:"name"`
	Way        string               `json:"way"` // page, phone, voice
	Lang       string               `json:"lang"`
	Text       string               `json:"text"`
	Asked      []string             `gorm:"serializer:json;type:jsonb" json:"asked"`
	Agreed     []string             `gorm:"serializer:json;type:jsonb" json:"agreed"`
	Withdrawn  map[string]time.Time `gorm:"serializer:json;type:jsonb" json:"withdrawn"`
	Sessions   []uint               `gorm:"serializer:json;type:jsonb" json:"sessions"` // the live shows they were in
	Code       string               `gorm:"index" json:"-"`                             // the hash of what opens their own page
}
