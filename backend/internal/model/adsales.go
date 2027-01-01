package model

import "time"

// AdSales is what a station sells of its ad breaks, and what goes on every quote.
type AdSales struct {
	ID          uint     `gorm:"primaryKey" json:"-"`
	StationID   uint     `gorm:"uniqueIndex" json:"-"`
	PerHour     int      `json:"per_hour"` // ads in an hour, at most. One at a time, with music in between
	Currency    string   `json:"currency"`
	Bands       []AdBand `gorm:"serializer:json;type:jsonb" json:"bands"`
	PerThousand int64    `json:"per_thousand"` // cents for an ad that a thousand people hear: only to suggest the prices
	Issuer      string   `json:"issuer"`       // who sells: name, address, tax number
	Mail        string   `json:"mail"`         // where the customers answer
	Tax         int      `json:"tax"`          // hundredths of a percent
	TaxName     string   `json:"tax_name"`
	Valid       int      `json:"valid"` // days a quote is good for
	Terms       string   `json:"terms"`
	Last        string   `json:"-"` // number given out last, "2027-012"
}

// AdBand is a price for some hours of some days.
type AdBand struct {
	From  int   `json:"from"` // hours, from 0 to 24
	To    int   `json:"to"`
	Days  []int `json:"days"`  // 1=Monday … 7=Sunday, empty: every day
	Price int64 `json:"price"` // cents for an ad
}

// Quote is an offer to a customer. Once it has left it stays as it is.
type Quote struct {
	ID        uint        `gorm:"primaryKey" json:"id"`
	StationID uint        `gorm:"uniqueIndex:idx_quote,priority:1" json:"-"`
	Number    string      `gorm:"uniqueIndex:idx_quote,priority:2" json:"number"`
	Day       string      `json:"day"`   // YYYY-MM-DD
	Until     string      `json:"until"` // good until
	State     string      `json:"state"` // draft, sent, yes, no
	Customer  string      `json:"customer"`
	Address   string      `json:"address"`
	Email     string      `json:"email"`
	Start     string      `json:"start"`
	End       string      `json:"end"`
	Lines     []QuoteLine `gorm:"serializer:json;type:jsonb" json:"lines"`
	Currency  string      `json:"currency"`
	Discount  int         `json:"discount"` // percent
	Tax       int         `json:"tax"`
	TaxName   string      `json:"tax_name"`
	Notes     string      `json:"notes"`
	Issuer    string      `json:"issuer"`
	Terms     string      `json:"terms"`
	People    bool        `json:"people"` // says how many people are listening at those times
	Locale    string      `json:"locale"`
	Sponsors  []uint      `gorm:"serializer:json;type:jsonb" json:"sponsors"` // made from it, when it became a yes
	SentAt    *time.Time  `json:"sent_at"`
	CreatedAt time.Time   `json:"created_at"`

	Sums QuoteSums `gorm:"-" json:"sums"`
}

// QuoteLine is some ads at some hours or, with a text, something else such as making the recording.
type QuoteLine struct {
	AdBand
	PerDay int     `json:"per_day"`
	Text   string  `json:"text"`
	Count  int     `json:"count"`  // ads in all, or how many of the other thing
	People float64 `json:"people"` // listening at those times, on average. 0: too little is known
}

type QuoteSums struct {
	Lines    int64 `json:"lines"`
	Discount int64 `json:"discount"`
	Tax      int64 `json:"tax"`
	Total    int64 `json:"total"`
}
