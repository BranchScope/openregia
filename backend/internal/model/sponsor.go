package model

import "time"

// SponsorDoor is the page of a sponsor: an address with a key, where they send recordings, ask for days and hours and read how
// it goes.
type SponsorDoor struct {
	ID         uint       `gorm:"primaryKey"`
	CampaignID uint       `gorm:"uniqueIndex"`
	StationID  uint       `gorm:"index"`
	Mail       string     // where the answers go, "": only on the page
	Locale     string     // of who used the page last
	Key        string     `gorm:"serializer:secret"`
	Hash       string     `gorm:"index"` // of the key, to find it
	SeenAt     *time.Time // when somebody opened it last
	Campaign   *Campaign  `gorm:"constraint:OnDelete:CASCADE"`
}

// SponsorPlan is when a sponsor goes on air.
type SponsorPlan struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Days      []int  `json:"days"`
	StartTime int    `json:"start_time"`
	EndTime   int    `json:"end_time"`
	PerDay    int    `json:"per_day"`
}

// SponsorAsk is what a sponsor asks for: a recording to put on air, or other days and hours. Nothing changes without a yes.
type SponsorAsk struct {
	ID         uint         `gorm:"primaryKey" json:"id"`
	CampaignID uint         `gorm:"index" json:"campaign_id"`
	StationID  uint         `gorm:"index" json:"-"`
	State      string       `json:"state"` // draft, waiting, yes, no
	Name       string       `json:"name"`  // of the recording. Empty: it is about the days and the hours
	Length     float64      `json:"length"`
	Instead    bool         `json:"instead"` // of the recordings that play now, or together with them
	Plan       *SponsorPlan `gorm:"serializer:json;type:jsonb" json:"plan"`
	Note       string       `json:"note"`
	Answer     string       `json:"answer"`
	AnsweredAt *time.Time   `json:"answered_at"`
	AnsweredBy string       `json:"answered_by,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
	Campaign   *Campaign    `gorm:"constraint:OnDelete:CASCADE" json:"-"`
}
