package model

// Feed lets a video program, such as OBS, go live as a DJ with its own sound and pictures.
type Feed struct {
	ID         uint   `gorm:"primaryKey" json:"-"`
	StationID  uint   `gorm:"index" json:"-"`
	StreamerID uint   `gorm:"uniqueIndex" json:"-"`
	Key        string `gorm:"serializer:secret" json:"key"`
	KeyHash    string `gorm:"uniqueIndex" json:"-"`
	Bare       bool   `json:"bare"` // the picture goes on as it comes, without the name of who is on air
}
