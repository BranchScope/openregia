package model

import "time"

// Goal is something the station needs money for. OpenRegia never touches the money: it counts what the services say has arrived, or
// what somebody writes by hand.
type Goal struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	Title     string    `json:"title"`
	Target    int64     `json:"target"` // cents. 0: no sum to reach, only thanks
	Currency  string    `json:"currency"`
	Before    int64     `json:"before"` // what there was already
	Link      string    `json:"link"`   // where to give
	Page      bool      `json:"page"`
	Video     string    `json:"video"` // always, sometimes. Empty: never
	Thanks    bool      `json:"thanks"`
	Amounts   bool      `json:"amounts"` // say how much each one gave
	Ask       bool      `json:"ask"`     // names wait for somebody of the station
	IsEnabled bool      `json:"is_enabled"`
	CreatedAt time.Time `json:"created_at"`

	Got    int64 `gorm:"-" json:"got"`
	Gifts  int64 `gorm:"-" json:"gifts"`
	Others int64 `gorm:"-" json:"others"` // gifts in another currency, that somebody has to count
}

// Gift is what somebody gave.
type Gift struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"uniqueIndex:idx_gift_ref,priority:1;index" json:"-"`
	GoalID    uint   `gorm:"index" json:"goal_id"`
	Service   string `gorm:"uniqueIndex:idx_gift_ref,priority:2" json:"service"` // hand, or one of gifts.Services
	Ref       string `gorm:"uniqueIndex:idx_gift_ref,priority:3" json:"-"`       // the same gift is told twice at times
	Name      string `json:"name"`                                               // empty: they want to stay unknown
	Text      string `json:"text"`                                               // only for the station
	Amount    int64  `json:"amount"`                                             // cents
	Currency  string `json:"currency"`
	Counts    int64  `json:"counts"` // in the currency of the goal
	Shown     bool   `json:"shown"`  // the name may be read by everybody

	SupporterID uint      `gorm:"index" json:"supporter_id"` // who got an address for it
	Receipt     string    `gorm:"index" json:"-"`            // the number the person reads, when it is not Ref
	CreatedAt   time.Time `json:"created_at"`
}

// GiftDoor is where the services knock, with what they sign their messages with.
type GiftDoor struct {
	ID        uint   `gorm:"primaryKey" json:"-"`
	StationID uint   `gorm:"uniqueIndex" json:"-"`
	KeyHash   string `gorm:"uniqueIndex" json:"-"`
	Key       string `gorm:"serializer:secret" json:"key"`
	Kofi      string `gorm:"serializer:secret" json:"kofi"`
	Stripe    string `gorm:"serializer:secret" json:"stripe"`
	Coffee    string `gorm:"serializer:secret" json:"coffee"`
}
