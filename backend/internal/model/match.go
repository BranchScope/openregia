package model

import "time"

// Match is a game that the station tells: its score, its clock, who scored. What happened is in its steps, one after the other, and
// everything that is seen is worked out from them. One match at a time is the one that people see.
type Match struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"-"`
	Sport     string     `json:"sport"` // football, basketball, volleyball, other
	Home      string     `json:"home"`
	Away      string     `json:"away"`
	Periods   []Period   `gorm:"serializer:json;type:jsonb" json:"periods"`
	Timed     bool       `json:"timed"` // it has a clock
	Down      bool       `json:"down"`  // which goes towards zero
	PadID     uint       `json:"pad_id"`
	Page      bool       `json:"page"`
	Video     bool       `json:"video"`
	Key       string     `gorm:"serializer:secret" json:"key"` // opens the page of who keeps the score
	KeyHash   string     `gorm:"index" json:"-"`
	IsOn      bool       `json:"is_on"`
	Score     string     `json:"score"` // for the lists: "2 – 1"
	OverAt    *time.Time `json:"over_at"`
	SessionID uint       `gorm:"index" json:"session_id"` // the live show that told it
	CreatedAt time.Time  `json:"created_at"`
}

// Period is a part of a match.
type Period struct {
	Name    string `json:"name"`
	Minutes int    `json:"minutes"` // 0: nobody knows
	Apart   bool   `json:"apart"`   // what is scored in it is counted on its own: the penalties
}

// MatchStep is something that happened, told once: op is the name that the phone gave it, so the same one sent twice counts once.
type MatchStep struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	StationID uint      `gorm:"index" json:"-"`
	MatchID   uint      `gorm:"uniqueIndex:idx_match_op,priority:1" json:"-"`
	Op        string    `gorm:"uniqueIndex:idx_match_op,priority:2" json:"op"`
	Kind      string    `json:"kind"`   // score, who, start, stop, clock, period, end, undo
	Team      int       `json:"team"`   // 0 home, 1 away
	Points    int       `json:"points"` // of a score
	Who       string    `json:"who"`
	Period    int       `json:"period"`
	Ms        int64     `json:"ms"`     // what the clock has to say
	Target    string    `json:"target"` // the step that undo takes away, or that who talks about
	By        string    `json:"by"`
	At        time.Time `json:"at"`
}
