package model

import "time"

// Stay is when somebody may come in. Nil: since ever, or for ever.
type Stay struct {
	From  *time.Time `json:"from,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

func (s Stay) Early(at time.Time) bool { return s.From != nil && at.Before(*s.From) }
func (s Stay) Over(at time.Time) bool  { return s.Until != nil && !at.Before(*s.Until) }
func (s Stay) Now(at time.Time) bool   { return !s.Early(at) && !s.Over(at) }

// TwoRule says which things need the yes of a second person. Station 0 is the whole server.
type TwoRule struct {
	StationID uint     `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Kinds     []string `gorm:"serializer:json;type:jsonb" json:"kinds"`
	Many      int      `json:"many"` // from how many tracks it counts
}

// TwoAsk is something that waits for a second person. It is done as it was asked, by who asked it.
type TwoAsk struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"station_id"`
	Kind       string     `json:"kind"`
	What       string     `json:"what"` // a text with an id: see i18n.Note
	Access     string     `json:"-"`    // the permission that it takes
	Method     string     `json:"-"`
	Path       string     `json:"-"`
	Body       string     `gorm:"serializer:secret" json:"-"` // there can be a password in it
	UserID     uint       `gorm:"index" json:"user_id"`
	UserName   string     `json:"user_name"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	Result     string     `gorm:"not null;default:''" json:"result"` // empty while it waits, then yes, no, late or error
	Error      string     `json:"error"`
	SecondID   uint       `json:"-"`
	SecondName string     `json:"second_name"`
	DoneAt     *time.Time `json:"done_at"`
}
