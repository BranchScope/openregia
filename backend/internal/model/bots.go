package model

import "time"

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

// BotAccount is what the station uses to join the calls of Telegram (a bot and an account) or Discord (a bot).
type BotAccount struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	StationID uint   `gorm:"index" json:"station_id"`
	Kind      string `json:"kind"` // telegram, discord
	Token     string `gorm:"serializer:secret" json:"token"`
	APIID     int    `json:"api_id"`
	APIHash   string `gorm:"serializer:secret" json:"api_hash"`
	Session   string `gorm:"serializer:secret" json:"-"` // the signed-in Telegram account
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
	Frames    string `json:"frames"`                           // of the video, as in LiveVideo
	Sound     string `gorm:"not null;default:''" json:"sound"` // of a call of Telegram: best (the same as nothing), balanced, light
	Volume    int    `json:"volume"`                           // percent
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
