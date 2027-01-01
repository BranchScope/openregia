package model

// OpenNumbers is the page with the numbers of a station for who may become a sponsor, behind a link that can be closed.
type OpenNumbers struct {
	ID        uint     `gorm:"primaryKey" json:"-"`
	StationID uint     `gorm:"uniqueIndex" json:"-"`
	Show      []string `gorm:"serializer:json;type:jsonb" json:"show"` // what the station lets them see
	Least     int      `json:"least"`                                  // people: a place with fewer is not named
	Words     string   `json:"words"`                                  // the station in its own words
	Contact   string   `json:"contact"`                                // who to write to
	Key       string   `gorm:"serializer:secret" json:"-"`
	Hash      string   `gorm:"index" json:"-"` // of the key, to find it
}

func (OpenNumbers) TableName() string { return "open_numbers" }
