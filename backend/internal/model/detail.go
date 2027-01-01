package model

import "time"

// What became of a proposal.
const (
	DetailWaiting  = "waiting" // somebody asked to look for it
	DetailOpen     = "open"
	DetailAccepted = "accepted"
	DetailRefused  = "refused"
	DetailNone     = "none" // nothing was found
)

// MediaDetail is what an open encyclopedia knows about a track and its file does not say. It changes nothing until somebody agrees.
type MediaDetail struct {
	MediaID   uint              `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Media     *Media            `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	State     string            `gorm:"index" json:"state"`
	How       string            `json:"how"`       // recognized from its sound, its code or its name
	Sure      bool              `json:"sure"`      // the length and the names agree
	Heard     string            `json:"heard"`     // what it was recognized as
	Recording string            `json:"recording"` // its number in MusicBrainz
	Fields    map[string]string `gorm:"serializer:json;type:jsonb" json:"fields"`
	Cover     bool              `json:"cover"` // there is one to propose: see App.proposedArt
	LookedAt  time.Time         `json:"looked_at"`
}
