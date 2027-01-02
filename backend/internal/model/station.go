package model

import (
	"cmp"
	"time"
)

type Station struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	UUID        string    `gorm:"type:uuid;default:gen_random_uuid();uniqueIndex" json:"uuid"` // in the addresses of the control panel
	Name        string    `gorm:"not null" json:"name" file:"-"`
	ShortName   string    `gorm:"uniqueIndex;not null" json:"short_name" file:"-"`
	Description string    `json:"description"`
	Genre       string    `json:"genre"`
	URL         string    `json:"url"`
	Timezone    string    `gorm:"default:Europe/Rome" json:"timezone"`
	IsEnabled   bool      `json:"is_enabled" file:"-"`
	CreatedAt   time.Time `json:"created_at"`
	LocalAds    bool      `gorm:"default:false" json:"-"` // some ads change with the place: see SyncLocal

	EnablePublicPage       bool `json:"enable_public_page"`
	EnableRequests         bool `json:"enable_requests"`
	RequestDelay           int  `json:"request_delay"`     // minutes before it airs
	RequestThreshold       int  `json:"request_threshold"` // minimum minutes since the last play
	EnableStreamers        bool `json:"enable_streamers"`
	DisconnectBan          int  `json:"disconnect_ban"` // seconds of block after being kicked out
	EnableOnDemand         bool `json:"enable_on_demand"`
	EnableOnDemandDownload bool `json:"enable_on_demand_download"`
	BackMinutes            int  `json:"back_minutes"` // how far back people can go while listening. 0: they cannot
	EnableHLS              bool `json:"enable_hls"`
	EnableTogether         bool `json:"enable_together"` // several devices can play the same instant
	EnableVotes            bool `json:"enable_votes"`
	EnableHearts           bool `json:"enable_hearts"` // listeners keep the tracks they like in a list of their own
	Dedications            bool `json:"dedications"`   // the words of those who request a track, once approved, are for everybody
	YearShown              int  `json:"-"`             // the last year whose story is public: see YearPage
	HideDays               bool `json:"hide_days"`     // no page with what went on air day by day
	EnableMessages         bool `json:"enable_messages"`
	EnableVoiceMessages    bool `json:"enable_voice_messages"` // listeners can record what they want to say
	TranscribeMessages     bool `json:"transcribe_messages"`   // and the server writes it down
	HistoryItems           int  `json:"history_items"`
	MaxListeners           int  `json:"max_listeners"`

	Broadcast      BroadcastConfig `gorm:"serializer:json;type:jsonb" json:"broadcast"`
	Branding       Branding        `gorm:"serializer:json;type:jsonb" json:"branding"`
	Access         AccessRules     `gorm:"serializer:json;type:jsonb" json:"access"`
	Recommend      Recommend       `gorm:"serializer:json;type:jsonb" json:"recommend"`
	Video          VideoConfig     `gorm:"serializer:json;type:jsonb" json:"video"`
	NextVote       NextVote        `gorm:"serializer:json;type:jsonb" json:"next_vote"`
	Audition       AuditionConfig  `gorm:"serializer:json;type:jsonb" json:"audition"`
	Submit         SubmitConfig    `gorm:"serializer:json;type:jsonb" json:"-" file:"name=submissions"` // it has a page of its own
	Host           HostConfig      `gorm:"serializer:json;type:jsonb" json:"host"`
	Meanwhile      Meanwhile       `gorm:"serializer:json;type:jsonb" json:"meanwhile"`
	Chart          ChartConfig     `gorm:"serializer:json;type:jsonb" json:"chart"`
	Alexa          Alexa           `gorm:"serializer:json;type:jsonb" json:"-"`                      // it has a page of its own
	Room           RoomConfig      `gorm:"serializer:json;type:jsonb" json:"-" file:"name=room"`     // this too
	Rotation       Rotation        `gorm:"serializer:json;type:jsonb" json:"-" file:"name=rotation"` // these two as well
	Energy         EnergyCurve     `gorm:"serializer:json;type:jsonb" json:"-" file:"name=energy"`
	PlanB          PlanB           `gorm:"serializer:json;type:jsonb" json:"-" file:"name=plan_b"`    // the one of every show that has none of its own
	ShiftLog       ShiftLogConfig  `gorm:"serializer:json;type:jsonb" json:"-" file:"name=shift_log"` // the sheet of each live show
	Words          WordsHunt       `gorm:"serializer:json;type:jsonb" json:"-"`
	Consent        Consent         `gorm:"serializer:json;type:jsonb" json:"-" file:"name=consent"`
	AirLog         AirLog          `gorm:"serializer:json;type:jsonb" json:"-" file:"name=air_log"`
	Found          Found           `gorm:"serializer:json;type:jsonb" json:"-" file:"name=directories"`
	Status         StatusPage      `gorm:"serializer:json;type:jsonb" json:"-" file:"name=status_page"`
	Forecast       ForecastConfig  `gorm:"serializer:json;type:jsonb" json:"-" file:"name=forecast"`
	Swap           *Swap           `gorm:"serializer:json;type:jsonb" json:"-" file:"-"` // the experiment going on
	Privacy        Privacy         `gorm:"serializer:json;type:jsonb" json:"-" file:"-"` // it has a page of its own
	Archive        OpenArchive     `gorm:"serializer:json;type:jsonb" json:"-" file:"-"` // so has this
	Pronunciations []Pronunciation `gorm:"serializer:json;type:jsonb" json:"pronunciations"`
	Cues           []Cue           `gorm:"serializer:json;type:jsonb" json:"-" file:"name=cues"` // the page of who directs has them

	MediaStorageID      uint `json:"media_storage_id" file:"-"`
	RecordingsStorageID uint `json:"recordings_storage_id" file:"-"`
	PodcastsStorageID   uint `json:"podcasts_storage_id" file:"-"`

	FallbackPath string `json:"fallback_path" file:"-"`
	ApiSecret    string `gorm:"serializer:secret" json:"-"` // key Liquidsoap uses to talk to OpenRegia
	HarborPass   string `gorm:"serializer:secret" json:"-"`

	NeedsRestart bool `gorm:"-" json:"needs_restart"`
	IsRunning    bool `gorm:"-" json:"is_running"`
	AsksGuests   bool `gorm:"-" json:"asks_guests"`  // there may be answers of the guests to look at
	PrivacyNews  int  `gorm:"-" json:"privacy_news"` // parts of the privacy notice that nobody here has read yet
	Artists      int  `gorm:"-" json:"artists"`      // tracks of the artists that wait for an answer
}

// Pronunciation is how the synthetic voices say a word that they get wrong.
type Pronunciation struct {
	Word string `json:"word"`
	Say  string `json:"say"`
}

// Cue is something that who directs a show says to the host with one button.
type Cue struct {
	Text    string `json:"text"`
	Seconds int    `json:"seconds"` // it counts down. 0: it does not
}

// WordsHunt is whether the server writes down by itself what is said in the recordings.
type WordsHunt struct {
	Mode    string `json:"mode"` // empty: no. once: those there are now. always: the new ones too
	Precise bool   `json:"precise"`
}

// NextVote lets the listeners choose the next track among some.
type NextVote struct {
	Enabled    bool `json:"enabled"`
	PlaylistID uint `json:"playlist_id" file:"playlist"` // where the choices come from. 0: all the tracks that can be requested
	Every      int  `json:"every"`                       // tracks between a vote and the next
	Choices    int  `json:"choices"`                     // 2 to 4
	Chat       bool `json:"chat"`                        // votes also arrive as comments of the live videos: 1, 2, 3
	Video      bool `json:"video"`                       // the live video shows it
}

// Meanwhile is what people find while OpenRegia is away and the music cannot go on.
type Meanwhile struct {
	Play       string `json:"play"` // empty: the music of OpenRegia. track, playlist, emergency: the emergency track. off: nothing
	MediaID    uint   `json:"media_id" file:"track"`
	PlaylistID uint   `json:"playlist_id" file:"playlist"`
	Words      string `json:"words"` // on the page that says so, in the place of the usual ones
}

// HostConfig is the synthetic voice that talks between the tracks.
type HostConfig struct {
	Enabled   bool     `json:"enabled"`
	Voice     string   `json:"voice"`
	Speed     float64  `json:"speed"`
	Every     int      `json:"every"` // tracks between a break and the next
	Days      []int    `json:"days" file:"day"`
	StartTime int      `json:"start_time" file:"time"` // HHMM. The same as the end: all day
	EndTime   int      `json:"end_time" file:"time"`
	Before    bool     `json:"before"`   // what has just played
	After     bool     `json:"after"`    // what comes next
	Requests  bool     `json:"requests"` // who asked for the track, and why
	Station   bool     `json:"station"`  // the name of the station
	Clock     bool     `json:"clock"`    // the time
	Lines     []string `json:"lines"`    // sentences of the station: one at each break, in turn
	Over      float64  `json:"over"`     // seconds of its last words that go over the beginning of the next track
	Vocals    bool     `json:"vocals"`   // where somebody sings, its last word comes just before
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
	PageFrames   string             `json:"page_frames"` // pictures a second, as in LiveVideo
	Layouts      map[string][]Piece `json:"layouts"`     // where the pieces go: wide, tall, wide_lyrics and tall_lyrics, only those that were changed
	PageServer   bool               `json:"page_server"` // the server sends the video of the public page, instead of letting each device draw it
	KeepShows    bool               `json:"keep_shows"`  // the video of the live shows stays next to their recording
	ShowQuality  string             `json:"show_quality"`
	ShowFrames   string             `json:"show_frames"`
	OneVideo     bool               `json:"one_video"` // the platforms get the same video, encoded once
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
	CrossfadeType      string  `json:"crossfade_type"` // none, normal, smart
	CrossfadeSeconds   float64 `json:"crossfade_seconds"`
	QueueLength        int     `json:"queue_length"`
	DuplicateWindow    int     `json:"duplicate_window"` // minutes
	DJBuffer           float64 `json:"dj_buffer"`        // seconds of reserve on the DJ's connection
	ListenBuffer       float64 `json:"listen_buffer"`    // seconds of reserve sent to whoever connects
	EncodeOnDemand     bool    `json:"encode_on_demand"` // the qualities are encoded only while somebody listens
	SleepMinutes       int     `json:"sleep_minutes"`    // without anybody listening, before the station sleeps. 0: it never does
	DJTimeout          int     `json:"dj_timeout"`       // seconds without data before closing the live show
	SafetySeconds      float64 `json:"safety_seconds"`   // how late a live show goes out, so that something can still be thrown away. 0: at once
	SafetyJingle       uint    `json:"safety_jingle"`    // the track that takes its place. 0: some of the music
	RecordStreams      bool    `json:"record_streams"`
	RecordVoices       bool    `json:"record_voices"`    // the host and each guest also on their own
	CleanRecordings    string  `json:"clean_recordings"` // a copy with a better sound: empty never, copy, use: in place of the recording
	LiveMessage        string  `json:"live_message"`
	AfterLive          string  `json:"after_live"`  // the track that a live show interrupted: empty goes on from where it was, next leaves it there
	CuePoints          string  `json:"cue_points"`  // who changes the points of the tracks in the studio: empty whoever goes live there, music who manages the music
	SampleRate         int     `json:"sample_rate"` // of the whole chain: 48000, or 0 for 44100
	Processing         string  `json:"processing"`  // none, soft, radio, voice, ear, stereotool
	Ear                Ear     `json:"ear"`
	HLSSound           string  `json:"hls_sound"` // of the automatic quality, as in Mount
	HLSEar             Ear     `json:"hls_ear"`
	StereoToolLibrary  string  `json:"stereo_tool_library" file:"-"`
	StereoToolPreset   string  `json:"stereo_tool_preset" file:"-"`
	StereoToolKey      string  `json:"stereo_tool_key" file:"-"`
	LoudnessEnabled    bool    `json:"loudness_enabled"`
	LoudnessTarget     float64 `json:"loudness_target"`
	AutoCue            bool    `json:"auto_cue"`
	SilenceSeconds     float64 `json:"silence_seconds"` // 0 = alarm off
	SilenceSkip        bool    `json:"silence_skip"`
	WriteTags          bool    `json:"write_tags"`
	HLSSegment         float64 `json:"hls_segment"`
	HLSSegments        int     `json:"hls_segments"`
	LowDelay           bool    `json:"low_delay"` // the automatic quality is heard about three seconds after the live moment
	Aside              bool    `json:"aside"`     // phones stay a minute behind the live moment, and go on playing when the line drops
	CustomTop          string  `json:"custom_top" file:"-"`
	CustomBeforeFade   string  `json:"custom_before_fade" file:"-"`
	CustomBeforeLive   string  `json:"custom_before_live" file:"-"`
	CustomBeforeOutput string  `json:"custom_before_output" file:"-"`
	CustomBottom       string  `json:"custom_bottom" file:"-"`
	RecordingsKeepDays int     `json:"recordings_keep_days"`
	VotesWeight        int     `json:"votes_weight"` // how much the votes change the rotation, 0 (not at all) to 100
	AdsGap             int     `json:"ads_gap"`      // minutes between two sponsors that compete
}

// Hz is how many samples a second the station has.
func (b *BroadcastConfig) Hz() int { return cmp.Or(b.SampleRate, 44100) }

// OnDemand tells whether the qualities rest while nobody listens. Those of a station that sleeps always do.
func (b *BroadcastConfig) OnDemand() bool { return b.EncodeOnDemand || b.SleepMinutes > 0 }

func DefaultBroadcast() BroadcastConfig {
	return BroadcastConfig{
		CrossfadeType: "normal", CrossfadeSeconds: 3, QueueLength: 4, DuplicateWindow: 120,
		DJBuffer: 1, ListenBuffer: 2, DJTimeout: 15, RecordStreams: true, LiveMessage: "Live", Processing: "none",
		LoudnessEnabled: true, LoudnessTarget: -16, AutoCue: true, SilenceSeconds: 20, WriteTags: true,
		HLSSegment: 4, HLSSegments: 6, AdsGap: 30,
	}
}

type AccessRules struct {
	BannedIPs       []string `json:"banned_ips" file:"-"`
	AllowedIPs      []string `json:"allowed_ips" file:"-"`
	BannedCountries []string `json:"banned_countries"`
	BannedAgents    []string `json:"banned_agents"`
	OnlySites       bool     `json:"only_sites"` // only these sites may have the station in their pages: see core/sites.go
	Sites           []string `json:"sites"`
	NoDirectories   bool     `json:"no_directories"` // not even the sites that list the radios
	Invite          Invite   `json:"invite"`
}

// Invite is what people hear on the other sites: a text read aloud, or a recording of the library.
type Invite struct {
	Text    string `json:"text"`
	Voice   string `json:"voice"`
	MediaID *uint  `json:"media_id" file:"track"`
}
