package model

import (
	"cmp"
	"time"

	"openregia/internal/audio"
)

type Streamer struct {
	ID              uint           `gorm:"primaryKey" json:"id"`
	StationID       uint           `gorm:"uniqueIndex:idx_streamer,priority:1" json:"station_id"`
	Username        string         `gorm:"uniqueIndex:idx_streamer,priority:2" json:"username"`
	PasswordHash    string         `json:"-"`
	DisplayName     string         `json:"display_name"`
	Comments        string         `json:"comments" file:"-"`
	IsActive        bool           `json:"is_active"`
	EnforceSchedule bool           `json:"enforce_schedule"`
	BlockedUntil    *time.Time     `json:"blocked_until"`
	StartsAt        *time.Time     `json:"starts_at"` // nobody comes in before, or after the end
	EndsAt          *time.Time     `json:"ends_at"`
	EndsTold        *time.Time     `json:"-"`
	ArtAt           int64          `json:"art_updated_at"`
	RemindMinutes   int            `gorm:"not null;default:60" json:"remind_minutes"` // before a shift, on Telegram. 0: never
	RemindedAt      *time.Time     `json:"-"`                                         // the start of the last shift they were reminded of
	Schedule        []ScheduleItem `gorm:"foreignKey:StreamerID;constraint:OnDelete:CASCADE" json:"schedule" file:"set"`
	Password        string         `gorm:"-" json:"password,omitempty"`
}

func (s *Streamer) Span() Stay { return Stay{s.StartsAt, s.EndsAt} }

// Name is the one the listeners read.
func (s *Streamer) Name() string { return cmp.Or(s.DisplayName, s.Username) }

type LiveSession struct {
	ID            uint        `gorm:"primaryKey" json:"id"`
	StationID     uint        `gorm:"index" json:"station_id"`
	StreamerID    uint        `gorm:"index" json:"streamer_id"`
	StartedAt     time.Time   `json:"started_at"`
	EndedAt       *time.Time  `json:"ended_at"`
	RecordingPath string      `json:"recording_path"`
	RecordingSize int64       `json:"recording_size"`
	EditedPath    string      `json:"edited_path"` // the copy without the pieces taken out
	EditedSize    int64       `json:"edited_size"`
	EditedLength  float64     `json:"edited_length"`
	Cuts          []audio.Cut `gorm:"serializer:json;type:jsonb" json:"-"`
	CleanPath     string      `json:"clean_path"` // the copy with a better sound
	CleanSize     int64       `json:"clean_size"`
	CleanWay      string      `json:"clean_way"`   // voices: made from each voice on its own. mix: from the recording alone
	CleanState    string      `json:"clean_state"` // waiting, working, error
	CleanError    string      `json:"-"`
	CleanUsed     bool        `json:"clean_used"` // it stands in for the recording, wherever this is used
	CleanFirst    bool        `json:"-"`          // the podcasts and the automations wait for it
	VideoPath     string      `json:"video_path"`
	VideoSize     int64       `json:"video_size"`
	VoicesPath    string      `json:"voices_path"` // each person on their own, in one archive
	VoicesSize    int64       `json:"voices_size"`
	Client        string      `json:"client"`
	Host          string      `json:"host"`       // the name of a DJ who was deleted: the recordings can stay
	EpisodeID     *uint       `json:"episode_id"` // the episode made out of the recording
	Season        int         `json:"season"`     // of the show, with the number of the episode: see breaks.go
	Number        int         `json:"number"`
	Ending        string      `json:"ending"` // how it ended, as far as it can be known: see planb.go
	PodcastID     uint        `gorm:"-" json:"podcast_id,omitempty"`
	Matches       []string    `gorm:"-" json:"matches,omitempty"` // the results of the games told in it
	Streamer      *Streamer   `gorm:"constraint:OnDelete:CASCADE" json:"streamer,omitempty"`
}

// Length is how long the copy that people hear lasts, more or less.
func (l *LiveSession) Length() float64 {
	if l.EditedPath != "" && l.EditedLength > 0 {
		return l.EditedLength
	}
	if l.EndedAt == nil {
		return 0
	}
	return l.EndedAt.Sub(l.StartedAt).Seconds()
}

// Who was live.
func (l *LiveSession) Who() string {
	if l.Streamer == nil {
		return l.Host
	}
	return l.Streamer.Name()
}

// Shift is a turn of a DJ that somebody else has to take, or took. The usual times of the week stay as they are.
type Shift struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	StationID  uint      `gorm:"index" json:"station_id"`
	StreamerID uint      `gorm:"index" json:"streamer_id"` // who cannot make it
	Start      time.Time `gorm:"index" json:"start"`
	End        time.Time `gorm:"column:until" json:"end"`
	Note       string    `json:"note"`
	TakenBy    *uint     `gorm:"index" json:"taken_by"`
	CreatedAt  time.Time `json:"created_at"`
}

// DJChat is a DJ who gets reminders on Telegram.
type DJChat struct {
	ID         uint  `gorm:"primaryKey"`
	StationID  uint  `gorm:"index"`
	StreamerID uint  `gorm:"index"`
	ChatID     int64 `gorm:"index"`
	Locale     string
	CreatedAt  time.Time
}

// Sound is the file to use for a show: the recording or its cleaned copy, as the station wants.
func (l *LiveSession) Sound() string {
	if l.CleanUsed && l.CleanPath != "" {
		return l.CleanPath
	}
	return l.RecordingPath
}
