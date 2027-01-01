package model

import "time"

type Media struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	StorageID  uint      `gorm:"uniqueIndex:idx_media_path,priority:1" json:"storage_id"`
	UniqueID   string    `gorm:"uniqueIndex" json:"unique_id"`
	SongID     string    `gorm:"index" json:"song_id"`
	Path       string    `gorm:"uniqueIndex:idx_media_path,priority:2" json:"path"`
	Title      string    `json:"title"`
	Artist     string    `json:"artist"`                                    // as people read it
	Artists    []string  `gorm:"serializer:json;type:jsonb" json:"artists"` // one by one: see core.Credit
	Album      string    `json:"album"`
	Genre      string    `json:"genre"`
	Lyrics     string    `json:"lyrics"`
	ISRC       string    `json:"isrc"`
	Year       string    `json:"year"`
	Label      string    `json:"label"`
	Composer   string    `json:"composer"`
	Length     float64   `json:"length"`
	Size       int64     `json:"size"`
	Mtime      int64     `json:"mtime"`
	UploadedAt time.Time `json:"uploaded_at"`
	ArtAt      int64     `json:"art_updated_at"`
	HasVideo   bool      `json:"has_video"`

	Amplify   *float64 `json:"amplify"`
	CueIn     *float64 `json:"cue_in"`
	CueOut    *float64 `json:"cue_out"`
	FadeIn    *float64 `json:"fade_in"`
	FadeOut   *float64 `json:"fade_out"`
	StartNext *float64 `json:"start_next"` // point (s) where the next track starts
	Vocals    *float64 `json:"vocals"`     // where the singing starts, put by hand. Negative: nobody sings

	Loudness   *float64 `json:"loudness"`
	TruePeak   *float64 `json:"true_peak"`
	AutoCueIn  *float64 `json:"auto_cue_in"`
	AutoCueOut *float64 `json:"auto_cue_out"`
	Analyzed   bool     `json:"analyzed"`

	// For those who mix or choose by tempo: measured only when a playlist needs it.
	BPM      float64    `gorm:"column:bpm" json:"bpm"`
	Key      string     `gorm:"column:music_key" json:"key"`
	Beats    MediaBeats `gorm:"serializer:json;type:jsonb" json:"-"`
	Measured bool       `json:"-"`

	Custom map[string]string `gorm:"serializer:json;type:jsonb" json:"custom_fields"`

	Playlists []PlaylistRef `gorm:"-" json:"playlists"`
	Faults    []string      `gorm:"-" json:"faults,omitempty"` // kinds of what is wrong in the file
}

// MediaBeats is where the beats of a track are at its two ends: see audio.Tempo.
type MediaBeats struct {
	In        float64 `json:"in"`
	InPeriod  float64 `json:"in_period"`
	Out       float64 `json:"out"`
	OutPeriod float64 `json:"out_period"`
	OutEnd    float64 `json:"out_end"`
	Steady    bool    `json:"steady"`
}

type PlaylistRef struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type UnprocessableMedia struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StorageID uint      `gorm:"uniqueIndex:idx_unproc,priority:1" json:"storage_id"`
	Path      string    `gorm:"uniqueIndex:idx_unproc,priority:2" json:"path"`
	Mtime     int64     `json:"mtime"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
}

type CustomField struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	Name      string `json:"name"`
	ShortName string `gorm:"uniqueIndex" json:"short_name"`
	AutoTag   string `json:"auto_tag"` // file tag to take the value from
}

// MediaSinging is where somebody was heard to begin to sing in a track. Negative: nobody was.
type MediaSinging struct {
	MediaID uint   `gorm:"primaryKey"`
	Media   *Media `gorm:"constraint:OnDelete:CASCADE"`
	At      float64
}

// MediaPoint is a place of a track that a DJ goes back to with a key: the chorus, the drop. It belongs to the library.
type MediaPoint struct {
	ID      uint    `gorm:"primaryKey" json:"-"`
	MediaID uint    `gorm:"uniqueIndex:idx_media_point,priority:1" json:"-"`
	Media   *Media  `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	N       int     `gorm:"uniqueIndex:idx_media_point,priority:2" json:"n"` // its key, from 1
	At      float64 `json:"at"`
	Name    string  `json:"name"`
}
