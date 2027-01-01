package model

type Branding struct {
	Accent     string  `json:"accent"`
	DefaultArt string  `json:"default_art" file:"-"`
	Background string  `json:"background" file:"-"`
	Logo       string  `json:"logo" file:"-"`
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
	Image string `json:"image" file:"own"`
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
	StationID uint           `json:"station_id" file:"station"`
	Text      string         `json:"text"`
	When      string         `json:"when"`             // always, on_air or live
	Slots     []ScheduleItem `json:"slots" file:"set"` // empty: at any time
}
