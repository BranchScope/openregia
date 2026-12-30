// Package model holds every entity saved in the database.
package model

import (
	"time"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------- users

type User struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	Email         string    `gorm:"uniqueIndex;not null" json:"email"`
	Name          string    `json:"name"`
	PasswordHash  string    `json:"-"`
	Locale        string    `json:"locale"` // empty = the browser's language
	Theme         string    `gorm:"default:system" json:"theme"`
	TotpSecret    string    `json:"-"`
	RecoveryCodes []string  `gorm:"serializer:json;type:jsonb" json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	Roles         []Role    `gorm:"many2many:user_roles;constraint:OnDelete:CASCADE" json:"roles"`

	Password    string `gorm:"-" json:"password,omitempty"`
	RoleIDs     []uint `gorm:"-" json:"role_ids,omitempty"`
	TwoFA       bool   `gorm:"-" json:"two_factor"`
	IsSuperRole bool   `gorm:"-" json:"is_admin"`
}

// AfterFind only tells the frontend that 2FA is on, never the secret.
func (u *User) AfterFind(*gorm.DB) error {
	u.TwoFA = u.TotpSecret != ""
	return nil
}

type Role struct {
	ID          uint             `gorm:"primaryKey" json:"id"`
	Name        string           `gorm:"not null" json:"name"`
	IsSuper     bool             `json:"is_super"`
	Global      []string         `gorm:"serializer:json;type:jsonb" json:"global"`
	Permissions []RolePermission `gorm:"constraint:OnDelete:CASCADE" json:"stations"`
	UserCount   int64            `gorm:"-" json:"user_count"`
}

// RolePermission lists the actions granted to a role on a single station.
type RolePermission struct {
	ID        uint     `gorm:"primaryKey" json:"-"`
	RoleID    uint     `gorm:"index" json:"-"`
	StationID uint     `gorm:"index" json:"station_id"`
	Actions   []string `gorm:"serializer:json;type:jsonb" json:"actions"`
}

type Session struct {
	ID        string    `gorm:"primaryKey" json:"id"` // sha256 of the token
	UserID    uint      `gorm:"index" json:"-"`
	TwoFAOk   bool      `json:"-"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	CreatedAt time.Time `json:"created_at"`
	LastSeen  time.Time `json:"last_seen"`
	ExpiresAt time.Time `gorm:"index" json:"expires_at"`
	Current   bool      `gorm:"-" json:"current"`
}

type ApiKey struct {
	ID        string     `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"index" json:"user_id"`
	Hash      string     `json:"-"`
	Comment   string     `json:"comment"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used"`
	User      *User      `gorm:"constraint:OnDelete:CASCADE" json:"user,omitempty"`
	Secret    string     `gorm:"-" json:"secret,omitempty"`
}

type Passkey struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"index" json:"-"`
	Name      string     `json:"name"`
	CredID    []byte     `gorm:"uniqueIndex" json:"-"`
	Data      []byte     `json:"-"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used"`
}

// LoginToken is for password recovery and single-use sign-in links.
type LoginToken struct {
	ID        uint   `gorm:"primaryKey"`
	UserID    uint   `gorm:"index"`
	Hash      string `gorm:"uniqueIndex"`
	ExpiresAt time.Time
}

type SettingRow struct {
	Key   string `gorm:"primaryKey"`
	Value []byte `gorm:"type:jsonb"`
}

type AuditLog struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time      `gorm:"index" json:"created_at"`
	UserID    uint           `json:"user_id"`
	UserName  string         `json:"user_name"`
	Operation string         `json:"operation"` // create, update, delete, action
	Class     string         `json:"class"`
	TargetID  string         `json:"target_id"`
	Target    string         `json:"target"`
	StationID uint           `gorm:"index" json:"station_id"`
	Changes   map[string]any `gorm:"serializer:json;type:jsonb" json:"changes"`
}

// ---------------------------------------------------------------- storage

const (
	StoreMedia      = "media"
	StoreRecordings = "recordings"
	StorePodcasts   = "podcasts"
	StoreBackup     = "backup"
)

type StorageLocation struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	Type       string `gorm:"index" json:"type"`
	Name       string `json:"name"`
	Adapter    string `gorm:"default:local" json:"adapter"` // local, s3, sftp
	Path       string `json:"path"`
	QuotaBytes int64  `json:"quota_bytes"`
	UsedBytes  int64  `json:"used_bytes"`

	S3Endpoint  string `json:"s3_endpoint"`
	S3Region    string `json:"s3_region"`
	S3Bucket    string `json:"s3_bucket"`
	S3AccessKey string `json:"s3_access_key"`
	S3SecretKey string `json:"-"`
	S3PathStyle bool   `json:"s3_path_style"`

	SftpHost     string `json:"sftp_host"`
	SftpPort     int    `json:"sftp_port"`
	SftpUser     string `json:"sftp_user"`
	SftpPassword string `json:"-"`
	SftpKey      string `json:"-"`
	SftpHostKey  string `json:"sftp_host_key"`

	SecretKey string `gorm:"-" json:"secret_key,omitempty"` // write only
	Password  string `gorm:"-" json:"password,omitempty"`   // write only
	Stations  int64  `gorm:"-" json:"stations"`

	MoveTo      uint       `json:"move_to"`   // everything is being moved to this storage
	MirrorID    uint       `json:"mirror_id"` // second copy, used when this storage does not respond
	MirrorAt    *time.Time `json:"mirror_at"`
	MirrorError string     `json:"mirror_error"`
	Transfer    any        `gorm:"-" json:"transfer,omitempty"` // progress of a copy under way
}

// ---------------------------------------------------------------- stations

type Station struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	UUID        string    `gorm:"type:uuid;default:gen_random_uuid();uniqueIndex" json:"uuid"` // in the addresses of the control panel
	Name        string    `gorm:"not null" json:"name"`
	ShortName   string    `gorm:"uniqueIndex;not null" json:"short_name"`
	Description string    `json:"description"`
	Genre       string    `json:"genre"`
	URL         string    `json:"url"`
	Timezone    string    `gorm:"default:Europe/Rome" json:"timezone"`
	IsEnabled   bool      `json:"is_enabled"`
	CreatedAt   time.Time `json:"created_at"`

	EnablePublicPage       bool `json:"enable_public_page"`
	EnableRequests         bool `json:"enable_requests"`
	RequestDelay           int  `json:"request_delay"`     // minutes before it airs
	RequestThreshold       int  `json:"request_threshold"` // minimum minutes since the last play
	EnableStreamers        bool `json:"enable_streamers"`
	DisconnectBan          int  `json:"disconnect_ban"` // seconds of block after being kicked out
	EnableOnDemand         bool `json:"enable_on_demand"`
	EnableOnDemandDownload bool `json:"enable_on_demand_download"`
	EnableHLS              bool `json:"enable_hls"`
	EnableVotes            bool `json:"enable_votes"`
	EnableMessages         bool `json:"enable_messages"`
	EnableVoiceMessages    bool `json:"enable_voice_messages"` // listeners can record what they want to say
	TranscribeMessages     bool `json:"transcribe_messages"`   // and the server writes it down
	HistoryItems           int  `json:"history_items"`
	MaxListeners           int  `json:"max_listeners"`

	Broadcast BroadcastConfig `gorm:"serializer:json;type:jsonb" json:"broadcast"`
	Branding  Branding        `gorm:"serializer:json;type:jsonb" json:"branding"`
	Access    AccessRules     `gorm:"serializer:json;type:jsonb" json:"access"`
	Recommend Recommend       `gorm:"serializer:json;type:jsonb" json:"recommend"`
	Video     VideoConfig     `gorm:"serializer:json;type:jsonb" json:"video"`
	NextVote  NextVote        `gorm:"serializer:json;type:jsonb" json:"next_vote"`
	Host      HostConfig      `gorm:"serializer:json;type:jsonb" json:"host"`

	MediaStorageID      uint `json:"media_storage_id"`
	RecordingsStorageID uint `json:"recordings_storage_id"`
	PodcastsStorageID   uint `json:"podcasts_storage_id"`

	FallbackPath string `json:"fallback_path"`
	ApiSecret    string `json:"-"` // key Liquidsoap uses to talk to OpenRegia
	HarborPass   string `json:"-"`

	NeedsRestart bool `gorm:"-" json:"needs_restart"`
	IsRunning    bool `gorm:"-" json:"is_running"`
}

// NextVote lets the listeners choose the next track among some.
type NextVote struct {
	Enabled    bool `json:"enabled"`
	PlaylistID uint `json:"playlist_id"` // where the choices come from. 0: all the tracks that can be requested
	Every      int  `json:"every"`       // tracks between a vote and the next
	Choices    int  `json:"choices"`     // 2 to 4
	Chat       bool `json:"chat"`        // votes also arrive as comments of the live videos: 1, 2, 3
	Video      bool `json:"video"`       // the live video shows it
}

// HostConfig is the synthetic voice that talks between the tracks.
type HostConfig struct {
	Enabled   bool     `json:"enabled"`
	Voice     string   `json:"voice"`
	Speed     float64  `json:"speed"`
	Every     int      `json:"every"` // tracks between a break and the next
	Days      []int    `json:"days"`
	StartTime int      `json:"start_time"` // HHMM. The same as the end: all day
	EndTime   int      `json:"end_time"`
	Before    bool     `json:"before"`   // what has just played
	After     bool     `json:"after"`    // what comes next
	Requests  bool     `json:"requests"` // who asked for the track, and why
	Station   bool     `json:"station"`  // the name of the station
	Clock     bool     `json:"clock"`    // the time
	Lines     []string `json:"lines"`    // sentences of the station: one at each break, in turn
	Over      float64  `json:"over"`     // seconds of its last words that go over the beginning of the next track
}

// VideoConfig is how the live video of the station looks, and whether people can watch it on the public page.
type VideoConfig struct {
	Still        bool               `json:"still"`         // without the bars that move with the music
	NoClips      bool               `json:"no_clips"`      // do not show the video of the tracks that have one
	HideNext     bool               `json:"hide_next"`     // do not say which track comes next
	HideAddress  bool               `json:"hide_address"`  // do not write the address of the station at the top
	Page         bool               `json:"page"`          // on the public page too
	Lyrics       bool               `json:"lyrics"`        // scrolling lyrics, for the tracks that have them
	LyricsOnline bool               `json:"lyrics_online"` // look for the missing ones on LRCLIB
	PageQuality  string             `json:"page_quality"`
	Layouts      map[string][]Piece `json:"layouts"`     // where the pieces go: wide, tall, wide_lyrics and tall_lyrics, only those that were changed
	PageServer   bool               `json:"page_server"` // the server sends the video of the public page, instead of letting each device draw it
	KeepShows    bool               `json:"keep_shows"`  // the video of the live shows stays next to their recording
	ShowQuality  string             `json:"show_quality"`
}

// Piece is one of the things in the live video, measured on a picture of 1280 x 720 points, or 720 x 1280.
type Piece struct {
	ID    string  `json:"id"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Size  float64 `json:"size,omitempty"`  // of the letters
	Align string  `json:"align,omitempty"` // center, right
	Text  string  `json:"text,omitempty"`
}

// OnDevice and FromServer tell where the video of the public page comes from. Both false: it is off.
func (v *VideoConfig) OnDevice() bool   { return v.Page && !v.PageServer }
func (v *VideoConfig) FromServer() bool { return v.Page && v.PageServer }

type BroadcastConfig struct {
	CrossfadeType       string  `json:"crossfade_type"` // none, normal, smart
	CrossfadeSeconds    float64 `json:"crossfade_seconds"`
	QueueLength         int     `json:"queue_length"`
	DuplicateWindow     int     `json:"duplicate_window"` // minutes
	DJBuffer            float64 `json:"dj_buffer"`        // seconds of reserve on the DJ's connection
	ListenBuffer        float64 `json:"listen_buffer"`    // seconds of reserve sent to whoever connects
	DJTimeout           int     `json:"dj_timeout"`       // seconds without data before closing the live show
	RecordStreams       bool    `json:"record_streams"`
	LiveMessage         string  `json:"live_message"`
	AfterLive           string  `json:"after_live"` // the track that a live show interrupted: empty goes on from where it was, next leaves it there
	Processing          string  `json:"processing"` // none, soft, radio, voice, stereotool
	StereoToolLibrary   string  `json:"stereo_tool_library"`
	StereoToolPreset    string  `json:"stereo_tool_preset"`
	StereoToolKey       string  `json:"stereo_tool_key"`
	LoudnessEnabled     bool    `json:"loudness_enabled"`
	LoudnessTarget      float64 `json:"loudness_target"`
	AutoCue             bool    `json:"auto_cue"`
	SilenceSeconds      float64 `json:"silence_seconds"` // 0 = alarm off
	SilenceSkip         bool    `json:"silence_skip"`
	WriteTags           bool    `json:"write_tags"`
	HLSSegment          float64 `json:"hls_segment"`
	HLSSegments         int     `json:"hls_segments"`
	CustomTop           string  `json:"custom_top"`
	CustomBeforeFade    string  `json:"custom_before_fade"`
	CustomBeforeLive    string  `json:"custom_before_live"`
	CustomBeforeOutput  string  `json:"custom_before_output"`
	CustomBottom        string  `json:"custom_bottom"`
	RecordingsKeepDays  int     `json:"recordings_keep_days"`
	VotesWeight         int     `json:"votes_weight"` // how much the votes change the rotation, 0 (not at all) to 100
	AdsGap              int     `json:"ads_gap"`      // minutes between two sponsors that compete
	SilenceDetectSource string  `json:"-"`
}

func DefaultBroadcast() BroadcastConfig {
	return BroadcastConfig{
		CrossfadeType: "normal", CrossfadeSeconds: 3, QueueLength: 4, DuplicateWindow: 120,
		DJBuffer: 1, ListenBuffer: 2, DJTimeout: 15, RecordStreams: true, LiveMessage: "Live", Processing: "none",
		LoudnessEnabled: true, LoudnessTarget: -16, AutoCue: true, SilenceSeconds: 20, WriteTags: true,
		HLSSegment: 4, HLSSegments: 6, AdsGap: 30,
	}
}

type Branding struct {
	Accent     string  `json:"accent"`
	DefaultArt string  `json:"default_art"`
	Background string  `json:"background"`
	Logo       string  `json:"logo"`
	PublicCSS  string  `json:"public_css"`
	PublicJS   string  `json:"public_js"`
	Tagline    string  `json:"tagline"`
	Contacts   string  `json:"contacts"`
	Privacy    string  `json:"privacy"`
	Instagram  string  `json:"instagram"`
	Facebook   string  `json:"facebook"`
	Whatsapp   string  `json:"whatsapp"`
	OfflineMsg string  `json:"offline_message"`
	Theme      string  `json:"theme"` // an official theme, or the id of one of Themes; empty: classic
	Themes     []Theme `json:"themes"`
}

// Theme is a look of the public page made by the station, starting from an official one.
type Theme struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Look    string  `json:"look"`    // the official theme its player comes from
	Accent  string  `json:"accent"`  // empty: the color of the station
	Page    string  `json:"page"`    // empty: the colors of the look, light and dark
	Font    string  `json:"font"`    // empty: the one of the look
	Corners string  `json:"corners"` // empty: the ones of the look
	Blocks  []Block `json:"blocks"`
}

// Block is a part of the public page below the player.
type Block struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Half  bool   `json:"half"` // next to another one, where there is room
	Title string `json:"title"`
	Text  string `json:"text"`
	Image string `json:"image"`
	Link  string `json:"link"`
}

// Recommend is the block of the public page that suggests other stations.
type Recommend struct {
	Enabled  bool          `json:"enabled"`
	Title    string        `json:"title"`     // empty: a standard title in the listener's language
	Place    string        `json:"place"`     // bottom or top
	Style    string        `json:"style"`     // cards, list or banner
	ShowSong bool          `json:"show_song"` // also say what is on air there
	MainLink bool          `json:"main_link"` // a link to the main station at the top of the page
	Stations []Recommended `json:"stations"`
}

type Recommended struct {
	StationID uint           `json:"station_id"`
	Text      string         `json:"text"`
	When      string         `json:"when"`  // always, on_air or live
	Slots     []ScheduleItem `json:"slots"` // empty: at any time
}

type AccessRules struct {
	BannedIPs       []string `json:"banned_ips"`
	AllowedIPs      []string `json:"allowed_ips"`
	BannedCountries []string `json:"banned_countries"`
	BannedAgents    []string `json:"banned_agents"`
}

type Mount struct {
	ID               uint   `gorm:"primaryKey" json:"id"`
	StationID        uint   `gorm:"index" json:"station_id"`
	Name             string `json:"name"` // e.g. radio.mp3
	DisplayName      string `json:"display_name"`
	IsDefault        bool   `json:"is_default"`
	IsVisible        bool   `json:"is_visible"`
	Format           string `json:"format"` // mp3, aac, aacplus, ogg, opus, flac
	Bitrate          int    `json:"bitrate"`
	RelayURL         string `json:"relay_url"`
	CustomURL        string `json:"custom_url"`
	IntroPath        string `json:"intro_path"`
	MaxListenerHours int    `json:"max_listener_hours"`
}

type HlsStream struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Name      string `json:"name"`
	Format    string `json:"format"` // aac, aacplus
	Bitrate   int    `json:"bitrate"`
}

type Relay struct {
	ID              uint   `gorm:"primaryKey" json:"id"`
	StationID       uint   `gorm:"index" json:"station_id"`
	DisplayName     string `json:"display_name"`
	Type            string `json:"type"` // icecast, shoutcast1, shoutcast2
	URL             string `json:"url"`
	Mount           string `json:"mount"`
	AdminUser       string `json:"admin_user"`
	AdminPassword   string `json:"admin_password"`
	IsVisible       bool   `json:"is_visible"`
	EnableAutodj    bool   `json:"enable_autodj"`
	SourceHost      string `json:"source_host"`
	SourcePort      int    `json:"source_port"`
	SourceMount     string `json:"source_mount"`
	SourceUser      string `json:"source_user"`
	SourcePassword  string `json:"source_password"`
	Format          string `json:"format"`
	Bitrate         int    `json:"bitrate"`
	IsPublic        bool   `json:"is_public"`
	ListenersTotal  int    `gorm:"-" json:"listeners_total"`
	ListenersUnique int    `gorm:"-" json:"listeners_unique"`
	LastError       string `gorm:"-" json:"last_error"`
}

// ---------------------------------------------------------------- media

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

// ---------------------------------------------------------------- playlist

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

	RemoteURL    string  `json:"remote_url"`
	RemoteType   string  `json:"remote_type"` // stream, playlist
	RemoteBuffer float64 `json:"remote_buffer"`

	Members []GroupMember `gorm:"serializer:json;type:jsonb" json:"members"`

	Mix   bool       `json:"mix"`                                     // tracks follow each other by tempo and key, on the beat
	Smart SmartRules `gorm:"serializer:json;type:jsonb" json:"smart"` // it fills by itself

	QueueResetAt time.Time `json:"-"`
	CreatedAt    time.Time `json:"created_at"`

	Schedule []ScheduleItem   `gorm:"foreignKey:PlaylistID;constraint:OnDelete:CASCADE" json:"schedule"`
	Folders  []PlaylistFolder `gorm:"constraint:OnDelete:CASCADE" json:"folders"`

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
	PlaylistID uint `json:"playlist_id"`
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
	PlaylistID *uint  `gorm:"index" json:"playlist_id,omitempty"`
	StreamerID *uint  `gorm:"index" json:"streamer_id,omitempty"`
	StartTime  int    `json:"start_time"` // HHMM
	EndTime    int    `json:"end_time"`   // HHMM
	StartDate  string `json:"start_date"` // YYYY-MM-DD or empty
	EndDate    string `json:"end_date"`
	Days       []int  `gorm:"serializer:json;type:jsonb" json:"days"` // 1=Monday … 7=Sunday
	LoopOnce   bool   `json:"loop_once"`
}

// ---------------------------------------------------------------- broadcast

type QueueItem struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index" json:"station_id"`
	Position   int        `json:"position"`
	MediaID    *uint      `gorm:"index" json:"media_id"`
	PlaylistID *uint      `gorm:"index" json:"playlist_id"`
	RequestID  *uint      `json:"request_id"`
	CampaignID *uint      `gorm:"index" json:"campaign_id"`
	AnnounceID *uint      `json:"announce_id"`
	MessageID  *uint      `json:"message_id"` // the voice of a listener
	Host       bool       `json:"host"`       // the synthetic voice that presents the tracks
	URI        string     `json:"-"`
	SongID     string     `json:"song_id"`
	Title      string     `json:"title"`
	Artist     string     `json:"artist"`
	Album      string     `json:"album"`
	Duration   float64    `json:"duration"`
	Manual     bool       `json:"manual"` // chosen by a person: never regenerate it
	IsJingle   bool       `json:"is_jingle"`
	Sent       bool       `json:"sent"` // already handed to Liquidsoap
	PlayAt     time.Time  `json:"play_at"`
	CreatedAt  time.Time  `json:"created_at"`
	Playlist   *Playlist  `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Media      *Media     `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Source     string     `gorm:"-" json:"source"`
	Log        []string   `gorm:"serializer:json;type:jsonb" json:"log"`
	Block      string     `json:"block"` // tracks of the same lineup block: they always stay together
	SentAt     *time.Time `json:"-"`
}

type SongHistory struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	StationID      uint       `gorm:"index:idx_hist,priority:1" json:"station_id"`
	StartedAt      time.Time  `gorm:"index:idx_hist,priority:2" json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	SongID         string     `gorm:"index" json:"song_id"`
	MediaID        *uint      `gorm:"index" json:"media_id"`
	PlaylistID     *uint      `gorm:"index" json:"playlist_id"`
	StreamerID     *uint      `json:"streamer_id"`
	RequestID      *uint      `json:"request_id"`
	CampaignID     *uint      `gorm:"index" json:"campaign_id"`
	AnnounceID     *uint      `json:"announce_id"`
	Host           bool       `json:"host"`
	Title          string     `json:"title"`
	Artist         string     `json:"artist"`
	Album          string     `json:"album"`
	Duration       float64    `json:"duration"`
	ListenersStart int        `json:"listeners_start"`
	ListenersEnd   int        `json:"listeners_end"`
	Unique         int        `gorm:"column:unique_listeners" json:"unique_listeners"`
	Delta          int        `json:"delta"`
	Visible        bool       `json:"visible"`
	Listened       *float64   `gorm:"column:listen_seconds" json:"listen_seconds"` // seconds listened, added up over everyone; nil until the track is over
}

type SongRequest struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"station_id"`
	MediaID   uint       `json:"media_id"`
	IPHash    string     `gorm:"index" json:"-"`
	Name      string     `json:"name"`
	Message   string     `json:"message"`
	CreatedAt time.Time  `json:"created_at"`
	PlayedAt  *time.Time `json:"played_at"`
	Media     *Media     `gorm:"constraint:OnDelete:CASCADE" json:"media"`
}

type SongVote struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"uniqueIndex:idx_vote,priority:1" json:"station_id"`
	SongID    string    `gorm:"uniqueIndex:idx_vote,priority:2" json:"song_id"`
	IPHash    string    `gorm:"uniqueIndex:idx_vote,priority:3" json:"-"`
	Value     int       `json:"value"`
	Title     string    `json:"title"`
	Artist    string    `json:"artist"`
	CreatedAt time.Time `json:"created_at"`
}

// Campaign is an advertiser: its recordings play a number of times a day, spread over the hours it chose.
type Campaign struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	Name      string    `json:"name"`
	Sector    string    `json:"sector"`     // two campaigns of the same sector keep their distance
	StartDate string    `json:"start_date"` // YYYY-MM-DD or empty
	EndDate   string    `json:"end_date"`
	Days      []int     `gorm:"serializer:json;type:jsonb" json:"days"` // 1=Monday … 7=Sunday, empty: every day
	StartTime int       `json:"start_time"`                             // HHMM. The same as the end: all day
	EndTime   int       `json:"end_time"`
	PerDay    int       `json:"per_day"`
	Spots     []uint    `gorm:"serializer:json;type:jsonb" json:"spots"` // media, one after the other
	Notes     string    `json:"notes"`
	IsEnabled bool      `json:"is_enabled"`
	CreatedAt time.Time `json:"created_at"`

	Today int            `gorm:"-" json:"today"` // plays
	Total int            `gorm:"-" json:"total"`
	Files []CampaignSpot `gorm:"-" json:"files"`
}

type CampaignSpot struct {
	ID     uint    `json:"id"`
	Title  string  `json:"title"`
	Length float64 `json:"length"`
}

// Announcement is something a synthetic voice says at a minute of the hour, such as the time and the weather.
type Announcement struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"station_id"`
	Name      string  `json:"name"`
	Minute    int     `json:"minute"`
	Days      []int   `gorm:"serializer:json;type:jsonb" json:"days"`
	StartTime int     `json:"start_time"` // HHMM. The same as the end: all day
	EndTime   int     `json:"end_time"`
	Voice     string  `json:"voice"`
	Speed     float64 `json:"speed"`
	Text      string  `json:"text"` // what to say, with {time}, {weather}, {station}
	City      string  `json:"city"` // the first of Cities, the only one up to 1.6.0
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Cities    []Place `gorm:"serializer:json;type:jsonb" json:"cities"` // the weather of each, one after the other
	IsEnabled bool    `json:"is_enabled"`

	Feeds     []string `gorm:"serializer:json;type:jsonb" json:"feeds"` // where {news} comes from: RSS or Atom
	NewsCount int      `json:"news_count"`                              // headlines
	NewsMore  bool     `json:"news_more"`                               // the first lines of each too, not only the title
	IntroID   *uint    `json:"intro_id"`                                // a jingle before the voice
	BedID     *uint    `json:"bed_id"`                                  // music under the voice
}

type Place struct {
	Name string  `json:"name"`
	Full string  `json:"full"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

func (n *Announcement) AfterFind(*gorm.DB) error {
	if len(n.Cities) == 0 && n.City != "" {
		n.Cities = []Place{{Name: n.City, Lat: n.Lat, Lon: n.Lon}}
	}
	return nil
}

// Pad is a button of the studio that plays a jingle or an effect over everything else.
type Pad struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"station_id"`
	MediaID   uint    `gorm:"index" json:"media_id"`
	Label     string  `json:"label"` // empty: the title of the track
	Color     string  `json:"color"`
	Mode      string  `json:"mode"` // once, loop (until it is pressed again) or hold (while it is pressed)
	Volume    float64 `json:"volume"`
	Duck      bool    `json:"duck"` // lowers the music while it plays
	Midi      int     `json:"midi"` // of a controller: 1 to 128 its keys, then its other buttons. 0 without
	Position  int     `json:"position"`
	Media     *Media  `gorm:"constraint:OnDelete:CASCADE" json:"-"`
}

type StudioMessage struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	Name      string    `json:"name"`
	Text      string    `json:"text"`
	IsRead    bool      `json:"is_read"`
	IPHash    string    `json:"-"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`

	Length  float64    `json:"length"`  // seconds, when it is a recorded voice
	Writing bool       `json:"writing"` // the server is writing down what it says
	AiredAt *time.Time `json:"aired_at"`
}

// ---------------------------------------------------------------- DJs

type Streamer struct {
	ID              uint           `gorm:"primaryKey" json:"id"`
	StationID       uint           `gorm:"uniqueIndex:idx_streamer,priority:1" json:"station_id"`
	Username        string         `gorm:"uniqueIndex:idx_streamer,priority:2" json:"username"`
	PasswordHash    string         `json:"-"`
	DisplayName     string         `json:"display_name"`
	Comments        string         `json:"comments"`
	IsActive        bool           `json:"is_active"`
	EnforceSchedule bool           `json:"enforce_schedule"`
	BlockedUntil    *time.Time     `json:"blocked_until"`
	ArtAt           int64          `json:"art_updated_at"`
	RemindMinutes   int            `gorm:"not null;default:60" json:"remind_minutes"` // before a shift, on Telegram. 0: never
	RemindedAt      *time.Time     `json:"-"`                                         // the start of the last shift they were reminded of
	Schedule        []ScheduleItem `gorm:"foreignKey:StreamerID;constraint:OnDelete:CASCADE" json:"schedule"`
	Password        string         `gorm:"-" json:"password,omitempty"`
}

type LiveSession struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	StationID     uint       `gorm:"index" json:"station_id"`
	StreamerID    uint       `gorm:"index" json:"streamer_id"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at"`
	RecordingPath string     `json:"recording_path"`
	RecordingSize int64      `json:"recording_size"`
	VideoPath     string     `json:"video_path"`
	VideoSize     int64      `json:"video_size"`
	Client        string     `json:"client"`
	EpisodeID     *uint      `json:"episode_id"` // the episode made out of the recording
	Streamer      *Streamer  `gorm:"constraint:OnDelete:CASCADE" json:"streamer,omitempty"`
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

// Automation does something by itself when something happens.
type Automation struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Name      string `json:"name"`
	IsEnabled bool   `json:"is_enabled"`
	When      string `gorm:"column:trigger" json:"when"`

	Listeners int   `json:"listeners"` // for "listeners": this many, or more
	Clock     int   `json:"clock"`     // for "clock": HHMM
	Days      []int `gorm:"serializer:json;type:jsonb" json:"days"`
	Pause     int   `json:"pause"` // minutes that must pass before it runs again

	Then      []AutoStep `gorm:"serializer:json;type:jsonb" json:"then"`
	LastRun   *time.Time `json:"last_run"`
	LastError string     `json:"last_error"`
}

// AutoStep is one of the things an automation does, in order.
type AutoStep struct {
	Do   string `json:"do"`
	ID   uint   `json:"id"`   // of what it acts on
	Text string `json:"text"` // to write
	Next bool   `json:"next"` // after the track, not over it
	Wait int    `json:"wait"` // seconds, for "wait"
}

// Alarm wakes a listener up with the radio.
type Alarm struct {
	ID        uint   `gorm:"primaryKey"`
	StationID uint   `gorm:"index"`
	Endpoint  string `gorm:"index"`
	Key       string
	Auth      string
	Locale    string
	Clock     int   // HHMM
	Days      []int `gorm:"serializer:json;type:jsonb"` // empty: once
	Timezone  string
	Rang      *time.Time
	CreatedAt time.Time
}

// Clip is a short video for social media, cut from the recording of a show.
type Clip struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"station_id"`
	SessionID uint      `gorm:"index" json:"session_id"`
	Title     string    `json:"title"`
	From      float64   `gorm:"column:from_sec" json:"from"` // seconds of the recording
	To        float64   `gorm:"column:to_sec" json:"to"`
	Shape     string    `json:"shape"`  // tall, wide
	Status    string    `json:"status"` // waiting, working, ready, error
	Progress  float64   `json:"progress"`
	Error     string    `json:"error"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// ---------------------------------------------------------------- listeners

type Listener struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index:idx_lst,priority:1" json:"station_id"`
	Mount     string     `json:"mount"`
	Kind      string     `json:"kind"` // stream, hls
	IP        string     `json:"ip"`
	Hash      string     `gorm:"index" json:"hash"`
	UserAgent string     `json:"user_agent"`
	Client    string     `json:"client"`
	OS        string     `json:"os"`
	Device    string     `json:"device"` // desktop, mobile, bot, other
	Country   string     `json:"country"`
	Region    string     `json:"region"`
	City      string     `json:"city"`
	Lat       float64    `json:"lat"`
	Lon       float64    `json:"lon"`
	StartedAt time.Time  `gorm:"index:idx_lst,priority:2" json:"started_at"`
	EndedAt   *time.Time `gorm:"index" json:"ended_at"`
	Bytes     int64      `json:"bytes"`
	Seconds   float64    `gorm:"-" json:"seconds"`
}

type Analytics struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	StationID uint      `gorm:"uniqueIndex:idx_an,priority:1" json:"station_id"` // 0 = all
	Period    string    `gorm:"uniqueIndex:idx_an,priority:2" json:"period"`     // hour, day
	Moment    time.Time `gorm:"uniqueIndex:idx_an,priority:3" json:"moment"`
	Min       int       `json:"min"`
	Max       int       `json:"max"`
	Avg       float64   `json:"avg"`
	Unique    int       `gorm:"column:unique_listeners" json:"unique"`
	Samples   int       `json:"-"`
}

// ---------------------------------------------------------------- integrations

type Webhook struct {
	ID        uint              `gorm:"primaryKey" json:"id"`
	StationID uint              `gorm:"index" json:"station_id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	IsEnabled bool              `json:"is_enabled"`
	Triggers  []string          `gorm:"serializer:json;type:jsonb" json:"triggers"`
	Config    map[string]string `gorm:"serializer:json;type:jsonb" json:"config"`
	LastSent  *time.Time        `json:"last_sent"`
	LastError string            `json:"last_error"`
}

// TrackLyrics are the lyrics found for a track, with their times. Empty text: looked for, not found.
type TrackLyrics struct {
	MediaID   uint `gorm:"primaryKey"`
	SongID    string
	Text      string
	CheckedAt time.Time
}

// LiveVideo is a platform where the station goes live with a video: YouTube, Twitch, Instagram...
// Show is what people know as one program, whatever it is made of.
type Show struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	StationID   uint       `gorm:"index" json:"station_id"`
	Name        string     `json:"name"`
	Text        string     `json:"text"`
	Hosts       []string   `gorm:"serializer:json;type:jsonb" json:"hosts"`
	Playlists   []uint     `gorm:"serializer:json;type:jsonb" json:"playlists"` // its times are those of these playlists
	Streamers   []uint     `gorm:"serializer:json;type:jsonb" json:"streamers"` // and of these DJs
	PodcastID   *uint      `json:"podcast_id"`
	AutoPublish bool       `json:"auto_publish"` // every new recording becomes an episode by itself
	Alerts      bool       `json:"alerts"`       // people can ask to know when it starts
	IsEnabled   bool       `json:"is_enabled"`
	ArtAt       int64      `json:"art_updated_at"`
	CreatedAt   time.Time  `json:"created_at"`
	AlertedAt   *time.Time `json:"-"`

	Announce     int        `json:"announce"` // minutes before the start when the integrations announce it: 0 the usual 30, -1 never
	AnnouncedFor *time.Time `json:"-"`        // the start already announced

	Art       string     `gorm:"-" json:"art"`
	Times     int        `gorm:"-" json:"times"` // in the next seven days
	Next      *time.Time `gorm:"-" json:"next"`
	Followers int64      `gorm:"-" json:"followers"`
}

// PushSub is a browser that wants to know when some shows start. Nothing says whose it is.
type PushSub struct {
	ID        uint   `gorm:"primaryKey"`
	StationID uint   `gorm:"uniqueIndex:idx_push,priority:1"`
	Endpoint  string `gorm:"uniqueIndex:idx_push,priority:2"`
	Key       string
	Auth      string
	Shows     []uint `gorm:"serializer:json;type:jsonb"`
	Locale    string
	CreatedAt time.Time
}

// TelegramChat is a person who holds the remote control on Telegram.
type TelegramChat struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ChatID    int64     `gorm:"uniqueIndex" json:"-"`
	UserID    uint      `gorm:"index" json:"-"`
	StationID uint      `json:"station_id"` // the one chosen in the chat
	Name      string    `json:"name"`
	Locale    string    `json:"-"`
	Alerts    bool      `json:"alerts"`
	Menu      int64     `gorm:"not null;default:0" json:"-"` // the message with the menu, which follows what is on air
	MenuAt    int64     `gorm:"not null;default:0" json:"-"` // when they last touched it
	CreatedAt time.Time `json:"created_at"`
}

type LiveVideo struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Address   string `json:"address"` // only when the platform gives a different one to everybody
	Key       string `json:"key"`
	Shape     string `json:"shape"`   // horizontal, vertical
	Quality   string `json:"quality"` // 2160 to 360
	IsEnabled bool   `json:"is_enabled"`

	// What it takes to ask the platform how many people are watching. Optional.
	Channel   string `json:"channel"`
	AppID     string `json:"app_id"`
	AppSecret string `json:"app_secret"`

	Status    string     `gorm:"-" json:"status"` // off, connecting, on_air, error
	Error     string     `gorm:"-" json:"error"`
	Since     *time.Time `gorm:"-" json:"since"`
	Viewers   *int       `gorm:"-" json:"viewers"`
	Uncounted string     `gorm:"-" json:"uncounted"` // why the viewers are not known
}

// ViewerSample is how many people followed the station on another platform, during five minutes.
type ViewerSample struct {
	ID        uint      `gorm:"primaryKey"`
	StationID uint      `gorm:"uniqueIndex:idx_viewers,priority:1"`
	Kind      string    `gorm:"uniqueIndex:idx_viewers,priority:2"` // live, call, all (everybody, listeners of the station included)
	RefID     uint      `gorm:"uniqueIndex:idx_viewers,priority:3"`
	Moment    time.Time `gorm:"uniqueIndex:idx_viewers,priority:4"`
	Platform  string
	Name      string // it stays readable after the live or the call has been deleted
	Max       int
	Avg       float64
	Samples   int // one a minute
}

// BotAccount is what the station uses to join the calls of Telegram (a bot and an account) or Discord (a bot).
type BotAccount struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Kind      string `json:"kind"` // telegram, discord
	Token     string `json:"token"`
	APIID     int    `json:"api_id"`
	APIHash   string `json:"api_hash"`
	Session   string `json:"-"` // the signed-in Telegram account
	IsEnabled bool   `json:"is_enabled"`
	Open      bool   `json:"open"` // whoever runs a group or a server can bring the station there, without asking first

	SignedIn bool      `gorm:"-" json:"signed_in"`
	State    *BotState `gorm:"-" json:"state"`
}

// BotCall is a call where the station plays: the voice chat of a Telegram group, a voice channel on Discord.
type BotCall struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	AccountID uint   `gorm:"index" json:"account_id"`
	Place     string `json:"place"`
	Title     string `json:"title"`
	Video     bool   `json:"video"`
	Quality   string `json:"quality"`
	Volume    int    `json:"volume"` // percent
	IsEnabled bool   `json:"is_enabled"`
	Asked     bool   `json:"asked"` // from there, with a command: it waits for a yes

	Status  string     `gorm:"-" json:"status"` // off, connecting, on_air, error
	Error   string     `gorm:"-" json:"error"`
	Since   *time.Time `gorm:"-" json:"since"`
	Viewers *int       `gorm:"-" json:"viewers"`
}

// BotState is what the program of the bots says about an account.
type BotState struct {
	Status string     `json:"status"` // connecting, waiting, ready, error
	Error  string     `json:"error"`
	Name   string     `json:"name"` // of the bot
	User   string     `json:"user"` // of the Telegram account
	Need   string     `json:"need"` // phone, code, password: the next step to sign in
	Invite string     `json:"invite"`
	Places []BotPlace `json:"places"`
}
type BotPlace struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"` // group, channel, voice, stage
}

type SftpUser struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	StationID    uint   `gorm:"index" json:"station_id"`
	Username     string `gorm:"uniqueIndex" json:"username"`
	PasswordHash string `json:"-"`
	PublicKeys   string `json:"public_keys"`
	Password     string `gorm:"-" json:"password,omitempty"`
}

// ---------------------------------------------------------------- podcasts

type Podcast struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	StationID     uint      `gorm:"index" json:"station_id"`
	StorageID     uint      `json:"storage_id"`
	GUID          string    `json:"guid"`
	Title         string    `json:"title"`
	Link          string    `json:"link"`
	Description   string    `json:"description"`
	Language      string    `json:"language"`
	Author        string    `json:"author"`
	Email         string    `json:"email"`
	Categories    []string  `gorm:"serializer:json;type:jsonb" json:"categories"`
	Explicit      bool      `json:"explicit"`
	IsEnabled     bool      `json:"is_enabled"`
	Source        string    `json:"source"` // manual, playlist
	PlaylistID    *uint     `json:"playlist_id"`
	AutoPublish   bool      `json:"auto_publish"`
	AllowDownload bool      `json:"allow_download"` // the button on the page; podcast apps download anyway
	ArtAt         int64     `json:"art_updated_at"`
	CreatedAt     time.Time `json:"created_at"`
	Episodes      int64     `gorm:"-" json:"episodes"`
}

type Episode struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	PodcastID   uint       `gorm:"index" json:"podcast_id"`
	GUID        string     `json:"guid"`
	Title       string     `json:"title"`
	Link        string     `json:"link"`
	Description string     `json:"description"`
	Season      int        `json:"season"`
	Number      int        `json:"number"`
	Explicit    bool       `json:"explicit"`
	PublishAt   *time.Time `json:"publish_at"`
	CreatedAt   time.Time  `json:"created_at"`
	MediaPath   string     `json:"media_path"`
	MediaName   string     `json:"media_name"`
	Mime        string     `json:"mime"`
	Size        int64      `json:"size"`
	Length      float64    `json:"length"`
	MediaID     *uint      `gorm:"index" json:"media_id"` // episode taken from the library
	ArtAt       int64      `json:"art_updated_at"`
	Podcast     *Podcast   `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	IsPublished bool       `gorm:"-" json:"is_published"`
}

// All lists the tables in the order they must be created.
func All() []any {
	return []any{
		&User{}, &Role{}, &RolePermission{}, &Session{}, &ApiKey{}, &Passkey{}, &LoginToken{}, &SettingRow{}, &AuditLog{},
		&StorageLocation{}, &Station{}, &Mount{}, &HlsStream{}, &Relay{},
		&Media{}, &TrackLyrics{}, &UnprocessableMedia{}, &CustomField{}, &Playlist{}, &PlaylistMedia{}, &PlaylistFolder{},
		&Streamer{}, &ScheduleItem{}, &LiveSession{}, &QueueItem{}, &SongHistory{}, &SongRequest{}, &SongVote{}, &Campaign{}, &Announcement{}, &StudioMessage{}, &Pad{}, &Shift{}, &DJChat{}, &Automation{}, &Alarm{},
		&Listener{}, &Analytics{}, &Webhook{}, &LiveVideo{}, &ViewerSample{}, &BotAccount{}, &BotCall{}, &SftpUser{}, &Podcast{}, &Episode{}, &Show{}, &Clip{}, &PushSub{}, &TelegramChat{},
	}
}
