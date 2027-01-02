package model

import "time"

// Tape is an old recording that somebody brought, with its mended copy. Both are where the recordings of the station are. See core/tapes.go.
type Tape struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	StationID uint       `gorm:"index" json:"-"`
	Name      string     `json:"name"` // of the file
	Title     string     `json:"title"`
	Day       string     `json:"day"`                                     // 1987-05-03, 1987-05 or 1987
	Days      []TapeDay  `gorm:"serializer:json;type:jsonb" json:"days"`  // those it could be, the most likely first
	Path      string     `json:"-"`                                       // empty: the station did not want the original any more
	Size      int64      `json:"size"`                                    //
	Length    float64    `json:"length"`                                  // of the original, in seconds
	CleanPath string     `json:"-"`                                       // the mended copy
	CleanSize int64      `json:"clean_size"`                              //
	CleanLong float64    `json:"clean_long"`                              // its length: what follows is in its seconds
	Leave     []string   `gorm:"serializer:json;type:jsonb" json:"leave"` // faults to leave as they are
	Found     TapeFaults `gorm:"serializer:json;type:jsonb" json:"found"` //
	Parts     []TapePart `gorm:"serializer:json;type:jsonb" json:"parts"` //
	State     string     `gorm:"index" json:"state"`                      // sound, words, ready, error: what there is to do
	Error     string     `json:"error"`                                   //
	NoWords   bool       `json:"no_words"`                                // nobody wants them written down
	SoundTook float64    `json:"-"`                                       // seconds of work: they say how long the next one takes
	WordsTook float64    `json:"-"`                                       //
	WordsLong float64    `json:"-"`                                       // seconds of sound that were listened to
	ByName    string     `json:"by_name"`                                 // who brought it
	CreatedAt time.Time  `json:"created_at"`                              //
	DoneAt    *time.Time `json:"done_at"`                                 //
}

// TapeDay is a date that a tape could have, and why.
type TapeDay struct {
	Day   string  `json:"day"`             // 05-03 when nobody said the year
	Years []int   `json:"years,omitempty"` // then those when it was that day of the week
	From  string  `json:"from"`            // name, words, file
	Said  string  `json:"said"`            // what says it
	At    float64 `json:"at"`              // and when, in the words
}

// TapeFaults is what was wrong with the sound. See clean.Faults.
type TapeFaults struct {
	Hum    []TapeHum `json:"hum"`
	Hiss   float64   `json:"hiss"`
	Clicks float64   `json:"clicks"`
	Sides  float64   `json:"sides"`
	Empty  string    `json:"empty"`
	Speed  float64   `json:"speed"`
}

type TapeHum struct {
	Hz   float64 `json:"hz"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
	DB   float64 `json:"db"`
}

// TapePart is a stretch of it: talk, music, both (somebody talks over it) or quiet.
type TapePart struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Kind string  `json:"kind"`
}

// ArchivePiece is something that is in a tape: a show, an interview. The server proposes it, a person confirms it, and then the memory of
// the station has it.
type ArchivePiece struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	StationID uint      `gorm:"index" json:"-"`
	TapeID    uint      `gorm:"index" json:"tape"`
	Start     float64   `json:"start"` // in the mended copy
	Until     float64   `json:"until"`
	Title     string    `json:"title"`
	Day       string    `json:"day"`
	Story     string    `json:"story"`
	Confirmed bool      `json:"confirmed"`
	ByHand    bool      `json:"-"` // somebody has touched it: the server does not propose it again
	CreatedAt time.Time `json:"created_at"`
}
