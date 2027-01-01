package model

import "time"

// Event is a night, a concert or a special show, with a page of its own.
type Event struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"not null;index" json:"station_id"`
	Title      string     `json:"title"`
	Text       string     `json:"text"`
	StartsAt   time.Time  `gorm:"not null" json:"starts_at"`
	EndsAt     time.Time  `gorm:"not null" json:"ends_at"`
	Place      string     `json:"place"`
	Address    string     `json:"address"`
	Tickets    string     `json:"tickets"`     // where they are sold: no money goes through here
	OnAir      bool       `json:"on_air"`      // the schedule shows it
	StreamerID *uint      `json:"streamer_id"` // who is live: it becomes one of their times
	Counted    bool       `json:"counted"`     // people can say that they will be there
	Remind     int        `json:"remind"`      // minutes before the start, for who asks. 0: no reminder
	Canceled   bool       `json:"canceled"`
	IsEnabled  bool       `json:"is_enabled"`
	ArtAt      int64      `json:"art_updated_at"`
	CreatedAt  time.Time  `json:"created_at"`
	RemindedAt *time.Time `json:"-"`
	Went       int64      `json:"-"` // how many had said so, once it is over and who they were is forgotten

	Art       string `gorm:"-" json:"art"`
	Going     int64  `gorm:"-" json:"going"`
	Followers int64  `gorm:"-" json:"followers"` // who asked for the reminder
}

func (v *Event) RemindAt() time.Time { return v.StartsAt.Add(-time.Duration(v.Remind) * time.Minute) }

// CanRemind tells whether there is still time to ask for the reminder.
func (v *Event) CanRemind(now time.Time) bool {
	return v.Remind > 0 && !v.Canceled && v.RemindedAt == nil && v.RemindAt().After(now)
}

// EventGoing is somebody who will be there: a key that only their browser knows, and nothing else.
type EventGoing struct {
	EventID   uint   `gorm:"primaryKey"`
	KeyHash   string `gorm:"primaryKey"`
	CreatedAt time.Time
	Event     *Event `gorm:"constraint:OnDelete:CASCADE"`
}
