package model

// PhoneLine is the VoIP number of a station: whoever calls it ends up among the guests of the live show.
type PhoneLine struct {
	ID         uint     `gorm:"primaryKey" json:"-"`
	StationID  uint     `gorm:"uniqueIndex" json:"-"`
	IsEnabled  bool     `json:"is_enabled"`
	Number     string   `json:"number"` // the one to say on air
	Server     string   `json:"server"`
	Transport  string   `json:"transport"` // udp, tcp, tls
	User       string   `gorm:"column:username" json:"user"`
	Login      string   `json:"login"` // only if the provider wants another name for the password
	Password   string   `gorm:"serializer:secret" json:"password"`
	Blocked    []string `gorm:"serializer:json;type:jsonb" json:"blocked"`
	RefuseAnon bool     `gorm:"not null;default:false" json:"refuse_anon"` // who hides their number
}
