package model

// MediaSound is what a track sounds like: the same recording is recognized by it, whatever the names say. The whole fingerprint
// is a file next to the waveform, here there is what it takes to look for it among all the others.
type MediaSound struct {
	MediaID  uint   `gorm:"primaryKey"`
	Media    *Media `gorm:"constraint:OnDelete:CASCADE"`
	Marks    []byte
	Codec    string
	Kbps     int
	Rate     int
	Channels int
	Bits     int
	Lossless bool
	Top      float64 // kHz: up to where there is any sound
	Compared bool
}

// MediaPair is two tracks that are the same recording, or two versions of a song. A has the lower number.
type MediaPair struct {
	AID   uint    `gorm:"primaryKey;autoIncrement:false"`
	BID   uint    `gorm:"primaryKey;autoIncrement:false;index"`
	A     *Media  `gorm:"foreignKey:AID;constraint:OnDelete:CASCADE"`
	B     *Media  `gorm:"foreignKey:BID;constraint:OnDelete:CASCADE"`
	Same  bool    // the same recording
	Apart bool    `gorm:"not null;default:false"` // somebody said that they are not
	Lacks float64 // seconds of music that A does not have, at its ends
	More  float64 // and B
	Odd   float64 // where they begin to differ, in seconds of A
}
