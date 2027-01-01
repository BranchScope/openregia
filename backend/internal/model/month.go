package model

import (
	"encoding/json"
	"time"
)

// MonthPost is who receives the page of the month, and how.
type MonthPost struct {
	ID        uint     `gorm:"primaryKey" json:"-"`
	StationID uint     `gorm:"uniqueIndex" json:"-"`
	Enabled   bool     `json:"enabled"`
	Mails     []string `gorm:"serializer:json;type:jsonb" json:"mails"`
	Telegram  bool     `json:"telegram"`
	Locale    string   `json:"locale"` // "": the one of OpenRegia
	Key       string   `gorm:"serializer:secret" json:"-"`
	Hash      string   `gorm:"index" json:"-"` // of the key of the private link, to find it
	Last      string   `json:"-"`              // the last month that left by itself, "2026-12"
}

// MonthSponsor is how a sponsor sees their own version.
type MonthSponsor struct {
	ID         uint      `gorm:"primaryKey"`
	CampaignID uint      `gorm:"uniqueIndex"`
	StationID  uint      `gorm:"index"`
	Mail       string    // where it goes, "": nowhere
	Key        string    `gorm:"serializer:secret"`
	Hash       string    `gorm:"index"`
	Campaign   *Campaign `gorm:"constraint:OnDelete:CASCADE"`
}

// MonthPage is a month that is over, as it was counted: who listened is not kept forever.
type MonthPage struct {
	ID         uint            `gorm:"primaryKey"`
	StationID  uint            `gorm:"uniqueIndex:idx_month_page,priority:1"`
	CampaignID uint            `gorm:"uniqueIndex:idx_month_page,priority:2"` // 0: the whole station
	Month      string          `gorm:"uniqueIndex:idx_month_page,priority:3"`
	Data       json.RawMessage `gorm:"type:jsonb"`
	MadeAt     time.Time
}

// MonthSent is a page on its way to somebody, or arrived.
type MonthSent struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"uniqueIndex:idx_month_sent,priority:1" json:"-"`
	Month      string     `gorm:"uniqueIndex:idx_month_sent,priority:2" json:"-"`
	CampaignID uint       `gorm:"uniqueIndex:idx_month_sent,priority:3" json:"campaign_id"`
	Dest       string     `gorm:"uniqueIndex:idx_month_sent,priority:4" json:"dest"` // an address, or "telegram 5": a chat
	SentAt     *time.Time `json:"sent_at"`
	Tries      int        `json:"tries"`
	TriedAt    *time.Time `json:"tried_at"`
	Error      string     `json:"error"`
}
