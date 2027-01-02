package model

import (
	"strconv"
	"time"

	"gorm.io/gorm"
)

// Clock is a typical hour of the radio: what plays at which minute. It holds for the hours of the week it is given.
type Clock struct {
	ID        uint        `gorm:"primaryKey" json:"id"`
	StationID uint        `gorm:"index" json:"station_id"`
	Name      string      `json:"name"`
	Color     string      `json:"color"`
	Slots     []ClockSlot `gorm:"serializer:json;type:jsonb" json:"slots"`
	Hours     []int       `gorm:"serializer:json;type:jsonb" json:"hours" file:"hours"` // from 0, Monday at midnight, to 167, Sunday at 23
	IsEnabled bool        `json:"is_enabled"`
	CreatedAt time.Time   `json:"created_at"`
	Worn      *Worn       `gorm:"-" json:"-"`
}

const (
	ClockPlaylist = "playlist"
	ClockAnnounce = "announcement"
	ClockRotation = "rotation" // back to the playlists that always play
)

type ClockSlot struct {
	At         int    `json:"at"` // the minute
	Do         string `json:"do"`
	PlaylistID uint   `json:"playlist_id" file:"playlist"`
	AnnounceID uint   `json:"announce_id" file:"announcement"`
	Count      int    `json:"count"` // how many tracks. 0: until the next slot that goes on like this one
	Sharp      bool   `json:"sharp"` // on the dot, even in the middle of a track
}

// Rundown is a show written down before it starts: what comes after what, for how long, and the words to read.
type Rundown struct {
	ID        uint          `gorm:"primaryKey" json:"id"`
	StationID uint          `gorm:"index" json:"station_id"`
	Name      string        `json:"name"`
	ShowID    *uint         `json:"show_id"`
	StartsAt  *time.Time    `json:"starts_at"`
	Items     []RundownItem `gorm:"serializer:json;type:jsonb" json:"items"`
	Key       string        `gorm:"index" json:"key"` // opens the prompter without an account
	StartedAt *time.Time    `json:"started_at"`       // nil: it is not on air
	Index     int           `gorm:"column:item" json:"index"`
	Since     *time.Time    `json:"since"` // when the item on air began
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type RundownItem struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"` // talk, track, guest, jingle, break
	Title   string  `json:"title"`
	Text    string  `json:"text"` // what the prompter shows
	Seconds int     `json:"seconds"`
	MediaID uint    `json:"media_id"`
	Took    float64 `json:"took"` // how long it lasted last time
}

// AfterFind names the items written before they had a name, always in the same way: two people who read them can tell which is which.
func (r *Rundown) AfterFind(*gorm.DB) error {
	for i := range r.Items {
		if r.Items[i].ID == "" {
			r.Items[i].ID = "i" + strconv.Itoa(i)
		}
	}
	return nil
}
