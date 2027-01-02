package model

import "time"

// Poster is what the station says about a picture that announces something. Posters draw themselves: there is a row only for what was
// corrected, for a guest, who is nowhere else, and for the look that every poster takes (kind "usual").
type Poster struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index:idx_poster,priority:1;not null" json:"-"`
	Kind      string    `gorm:"index:idx_poster,priority:2;not null" json:"kind"` // show, episode, event, guest, usual
	RefID     uint      `gorm:"index:idx_poster,priority:3;not null;default:0" json:"ref_id"`
	ShowID    *uint     `json:"show_id"` // where the guest will be: the day and the time come from there
	Title     string    `json:"title"`   // empty, here and below: what it says by itself
	Line      string    `json:"line"`
	When      string    `gorm:"column:when_text" json:"when"`
	Style     string    `json:"style"` // see video.PosterStyles
	Logo      *bool     `json:"logo"`
	ArtAt     int64     `json:"art_updated_at"` // a photo only for the poster
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
