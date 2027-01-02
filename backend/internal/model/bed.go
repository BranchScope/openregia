package model

// Bed is music for under the voice that lasts as long as who talks: it begins, goes round in the middle, and closes with its own
// last hit. Times are in seconds of the track. See core/beds.go.
type Bed struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	StationID uint    `gorm:"index" json:"station_id"`
	MediaID   uint    `gorm:"index" json:"media_id" file:"track"`
	Name      string  `json:"name"` // empty: the title of the track
	Color     string  `json:"color"`
	Volume    float64 `json:"volume"`
	Under     float64 `json:"under"` // how loud it is while somebody talks: 1 is as it is
	Start     float64 `json:"start"`
	LoopFrom  float64 `json:"loop_from"`
	LoopTo    float64 `json:"loop_to"`
	Hit       float64 `json:"hit"` // the last one. -1: there is none, and it fades out
	Bar       float64 `json:"bar"` // how long a bar is: the hit comes at the beginning of one. 0: nobody knows, and it comes at once
	Position  int     `json:"position"`
	Media     *Media  `gorm:"constraint:OnDelete:CASCADE" json:"-"`
}
