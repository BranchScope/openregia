package model

import "time"

// SocialAccount is a place where the station publishes its episodes and its short videos.
type SocialAccount struct {
	ID         uint         `gorm:"primaryKey" json:"id"`
	StationID  uint         `gorm:"index;not null" json:"-"`
	Kind       string       `gorm:"not null" json:"kind"` // youtube, telegram, mastodon
	Name       string       `json:"name"`                 // as the platform calls it
	Place      string       `json:"place"`                // the channel on Telegram and on YouTube, the address of the server of Mastodon
	Link       string       `json:"link"`
	ClientID   string       `json:"client_id"` // of the project that the station has at Google
	Secret     string       `gorm:"serializer:secret" json:"-"`
	Token      string       `gorm:"serializer:secret" json:"-"`
	Visibility string       `json:"visibility"` // the usual one
	Limits     SocialLimits `gorm:"serializer:json;type:jsonb" json:"limits"`
	Error      string       `json:"error"` // what a person has to put right before anything else can leave
	CreatedAt  time.Time    `json:"created_at"`
}

// SocialLimits is how much a place takes. Every server of Mastodon has its own.
type SocialLimits struct {
	Text  int   `json:"text"` // letters
	Link  int   `json:"link"` // how many an address counts for. 0: as many as it has
	Image int64 `json:"image"`
	Video int64 `json:"video"` // bytes, sound too
}

// Post is something that leaves for one or more places together, each with its own words. Nothing leaves before a yes.
type Post struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StationID  uint       `gorm:"index;not null" json:"-"`
	About      string     `gorm:"index;not null" json:"about"` // "episode-12", "clip-3", or the key of a poster
	Title      string     `json:"title"`
	Lang       string     `json:"lang"`
	Shape      string     `json:"shape"` // of the poster
	State      string     `gorm:"index;not null" json:"state"`
	At         *time.Time `json:"at"` // not before. Empty: as soon as there is the yes
	By         string     `json:"by"`
	ApprovedBy string     `json:"approved_by"`
	ApprovedAt *time.Time `json:"approved_at"`
	CreatedAt  time.Time  `json:"created_at"`

	Parts []PostPart `gorm:"constraint:OnDelete:CASCADE" json:"parts"`
}

// The states of a post: a draft waits for the yes, and ready waits for its time.
const (
	PostDraft = "draft"
	PostReady = "ready"
	PostDone  = "done" // every part has ended, well or not
)

// PostPart is a post in one of its places.
type PostPart struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	PostID     uint       `gorm:"index;not null" json:"-"`
	AccountID  uint       `gorm:"index;not null" json:"account_id"`
	Kind       string     `json:"kind"` // and Name: they stay when the account is not there any more
	Name       string     `json:"name"`
	On         bool       `gorm:"column:is_on" json:"on"`
	Title      string     `json:"title"`
	Text       string     `json:"text"`
	Visibility string     `json:"visibility"`
	With       string     `gorm:"column:sends" json:"with"` // video, sound, picture
	State      string     `json:"state"`                    // see the constants below. Empty: nobody has said yes
	Progress   float64    `json:"progress"`
	Error      string     `json:"error"`
	URL        string     `json:"url"`
	Session    string     `gorm:"serializer:secret" json:"-"` // where an upload to YouTube had arrived: whoever has it can upload
	FirstAt    *time.Time `json:"-"`                          // when it was tried the first time
	Tries      int        `json:"-"`
	NextAt     *time.Time `json:"next_at"`
	SentAt     *time.Time `json:"sent_at"`
}

const (
	PartWaiting = "waiting"
	PartMaking  = "making"  // the file is being prepared
	PartSending = "sending" //
	PartSent    = "sent"
	PartError   = "error"
	PartUnsure  = "unsure" // the line dropped at the end: it may be there. Nobody sends it twice without looking
)
