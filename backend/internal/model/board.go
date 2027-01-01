package model

import "time"

// BoardItem is what the people of a station write to each other: something to do, something for the next shift, or something to
// remember. It can be about a track or an episode, and it goes away with them.
type BoardItem struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"station_id"`
	Kind       string     `json:"kind"` // todo, shift, note
	Text       string     `json:"text"`
	Day        string     `json:"day"`                     // by when, 2006-01-02. Empty: no hurry
	UserID     *uint      `gorm:"index" json:"user_id"`    // who has to act
	StreamerID *uint      `gorm:"index" json:"dj_id"`      // the same, for a DJ without an account
	MediaID    *uint      `gorm:"index" json:"media_id"`   //
	EpisodeID  *uint      `gorm:"index" json:"episode_id"` //
	ByID       uint       `json:"by_id"`                   // 0: a DJ without an account
	ByName     string     `json:"by_name"`
	DoneAt     *time.Time `json:"done_at"`
	DoneBy     string     `json:"done_by"`
	Reminded   string     `gorm:"not null;default:''" json:"-"` // the day they were reminded of
	CreatedAt  time.Time  `json:"created_at"`
	User       *User      `gorm:"constraint:OnDelete:SET NULL" json:"-"`
	Streamer   *Streamer  `gorm:"constraint:OnDelete:SET NULL" json:"-"`
	Media      *Media     `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Episode    *Episode   `gorm:"constraint:OnDelete:CASCADE" json:"-"`
}
