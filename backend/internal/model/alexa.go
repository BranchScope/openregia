package model

// Alexa is the skill of a station, which its owner publishes with their own account at Amazon.
type Alexa struct {
	Enabled bool   `json:"enabled"`
	SkillID string `json:"skill_id"` // given by Amazon: who calls has to say it
	Name    string `json:"name"`     // what people say to open it
	Locale  string `json:"locale"`   // of OpenRegia, such as "it"
}
