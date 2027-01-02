package model

import "time"

const (
	PlaylistDefault    = "default"
	PlaylistPerSongs   = "per_songs"
	PlaylistPerMinutes = "per_minutes"
	PlaylistPerHour    = "per_hour"
	PlaylistAdvanced   = "advanced"

	SourceSongs  = "songs"
	SourceRemote = "remote"
	SourceGroup  = "group"

	OrderShuffle    = "shuffle"
	OrderRandom     = "random"
	OrderSequential = "sequential"
)

type Playlist struct {
	ID              uint   `gorm:"primaryKey" json:"id"`
	StationID       uint   `gorm:"index" json:"station_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Color           string `json:"color"`
	IsEnabled       bool   `json:"is_enabled"`
	Type            string `json:"type"`
	Source          string `json:"source"`
	Order           string `gorm:"column:play_order" json:"order"`
	Weight          int    `json:"weight"`
	PerSongs        int    `json:"per_songs"`
	PerMinutes      int    `json:"per_minutes"`
	PerHourMinute   int    `json:"per_hour_minute"`
	IsJingle        bool   `json:"is_jingle"`
	AvoidDuplicates bool   `json:"avoid_duplicates"`
	Interrupt       bool   `json:"interrupt"`
	InRequests      bool   `json:"include_in_requests"`
	InOnDemand      bool   `json:"include_in_on_demand"`

	RemoteURL    string  `json:"remote_url" file:"url"`
	RemoteType   string  `json:"remote_type"` // stream, playlist
	RemoteBuffer float64 `json:"remote_buffer"`

	Members []GroupMember `gorm:"serializer:json;type:jsonb" json:"members"`

	Mix   bool       `json:"mix"`                                     // tracks follow each other by tempo and key, on the beat
	Smart SmartRules `gorm:"serializer:json;type:jsonb" json:"smart"` // it fills by itself

	QueueResetAt time.Time `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	SeasonOn     *bool     `json:"-"` // what the special period going on says of it, for the queries. nil: nothing
	Worn         *Worn     `gorm:"-" json:"-"`

	Schedule []ScheduleItem   `gorm:"foreignKey:PlaylistID;constraint:OnDelete:CASCADE" json:"schedule" file:"set"`
	Folders  []PlaylistFolder `gorm:"constraint:OnDelete:CASCADE" json:"folders" file:"path"`

	NumSongs    int64   `gorm:"-" json:"num_songs"`
	TotalLength float64 `gorm:"-" json:"total_length"`
}

// SmartRules choose the tracks of a playlist by what they are.
type SmartRules struct {
	Enabled bool        `json:"enabled"`
	Any     bool        `json:"any"` // one rule is enough. Otherwise all of them
	Rules   []SmartRule `json:"rules"`
	Limit   int         `json:"limit"` // how many at most. 0: all
	Sort    string      `json:"sort"`  // which ones first, when there is a limit
}

type SmartRule struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// GroupMember is a slot of the lineup: "take Count tracks from playlist X".
type GroupMember struct {
	PlaylistID uint `json:"playlist_id" file:"playlist"`
	Count      int  `json:"count"`
}

type PlaylistMedia struct {
	ID         uint `gorm:"primaryKey" json:"id"`
	PlaylistID uint `gorm:"uniqueIndex:idx_pl_media,priority:1" json:"playlist_id"`
	MediaID    uint `gorm:"uniqueIndex:idx_pl_media,priority:2;index" json:"media_id"`
	Position   int  `json:"position"`    // order chosen by the user
	ShufflePos int  `json:"-"`           // order of the current shuffled round
	Pending    bool `json:"pending"`     // still to be played in this round
	FromFolder bool `json:"from_folder"` // added by a linked folder
	FromRules  bool `json:"from_rules"`  // added by the rules of the playlist

	Playlist *Playlist `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Media    *Media    `gorm:"constraint:OnDelete:CASCADE" json:"media,omitempty"`
}

type PlaylistFolder struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	PlaylistID uint   `gorm:"index" json:"playlist_id"`
	Path       string `json:"path"`
}

type ScheduleItem struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	PlaylistID *uint  `gorm:"index" json:"playlist_id,omitempty" file:"-"`
	StreamerID *uint  `gorm:"index" json:"streamer_id,omitempty" file:"-"`
	StartTime  int    `json:"start_time" file:"time"` // HHMM
	EndTime    int    `json:"end_time" file:"time"`   // HHMM
	StartDate  string `json:"start_date"`             // YYYY-MM-DD or empty
	EndDate    string `json:"end_date"`
	Days       []int  `gorm:"serializer:json;type:jsonb" json:"days" file:"day"` // 1=Monday … 7=Sunday
	LoopOnce   bool   `json:"loop_once"`
	EventID    *uint  `gorm:"index" json:"-"` // it is the time of an event, and goes with it
}
