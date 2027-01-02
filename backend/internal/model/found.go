package model

// Found is what the directories of radio stations ask, and the station does not say anywhere else.
type Found struct {
	City      string            `json:"city"`
	Country   string            `json:"country"`   // two letters
	Languages []string          `json:"languages"` // of who speaks on air: en, it
	Genres    []string          `json:"genres"`
	About     string            `json:"about"` // longer than the description of the station. Empty: that one
	Sent      map[string]string `json:"sent" file:"-"`
	Tell      bool              `json:"tell"` // the stream says who it is to the directories that read it: see core.FoundHeads
	Cars      bool              `json:"cars"` // the file for the car radios is open: see core.CarFile
	Waves     []Wave            `json:"waves"`
}

// Wave is a place of the station on FM or DAB. From these numbers a car works out where to look on the internet.
type Wave struct {
	Kind string  `json:"kind"`          // fm, dab
	ECC  string  `json:"ecc"`           // the country, in two letters or digits
	MHz  float64 `json:"mhz,omitempty"` // fm
	PI   string  `json:"pi,omitempty"`
	EID  string  `json:"eid,omitempty"` // dab
	SID  string  `json:"sid,omitempty"`
	SC   string  `json:"sc,omitempty"` // SCIdS: 0 for nearly everybody
}
