package model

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
	Sound            string `json:"sound"` // empty as the station, plain nothing changes the music, ear its own
	Ear              Ear    `gorm:"serializer:json;type:jsonb" json:"ear"`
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
	AdminPassword   string `gorm:"serializer:secret" json:"admin_password"`
	IsVisible       bool   `json:"is_visible"`
	EnableAutodj    bool   `json:"enable_autodj"`
	SourceHost      string `json:"source_host"`
	SourcePort      int    `json:"source_port"`
	SourceMount     string `json:"source_mount"`
	SourceUser      string `json:"source_user"`
	SourcePassword  string `gorm:"serializer:secret" json:"source_password"`
	Format          string `json:"format"`
	Bitrate         int    `json:"bitrate"`
	IsPublic        bool   `json:"is_public"`
	ListenersTotal  int    `gorm:"-" json:"listeners_total"`
	ListenersUnique int    `gorm:"-" json:"listeners_unique"`
	LastError       string `gorm:"-" json:"last_error"`
}
