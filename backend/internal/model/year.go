package model

// YearPage is how a station tells its year to everybody. The numbers of a year that is over are kept with the months: see MonthPage.
type YearPage struct {
	ID        uint     `gorm:"primaryKey" json:"-"`
	StationID uint     `gorm:"uniqueIndex:idx_year_page,priority:1" json:"-"`
	Year      int      `gorm:"uniqueIndex:idx_year_page,priority:2" json:"year"`
	IsPublic  bool     `json:"is_public"`
	Hidden    []string `gorm:"serializer:json;type:jsonb" json:"hidden"` // the parts that only the station sees
	Words     string   `json:"words"`                                    // of the station, to who listens
}
