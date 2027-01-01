package model

import "time"

// EpisodePlay is one person with one episode, in one day: their app may ask for it in a hundred pieces. No address is kept, only a
// fingerprint that is another one the day after.
type EpisodePlay struct {
	ID        uint         `gorm:"primaryKey"`
	StationID uint         `gorm:"index:idx_episode_play_day,priority:1"`
	PodcastID uint         `gorm:"not null"`
	EpisodeID uint         `gorm:"uniqueIndex:idx_episode_play,priority:1,where:hash <> ''"`
	Day       string       `gorm:"uniqueIndex:idx_episode_play,priority:2,where:hash <> '';index:idx_episode_play_day,priority:2"` // in the time zone of the station
	Hash      string       `gorm:"uniqueIndex:idx_episode_play,priority:3,where:hash <> ''"`                                       // empty once it is old
	Country   string       // empty: unknown
	Client    string       // the app. "page": the public page of the station
	Device    string       // bot: a robot, never counted
	Asks      int          // requests for the file, those that are not listening too
	Seconds   float64      // of sound it took, each second once
	Counted   bool         // a real listen
	Length    float64      // of the episode
	Took      [][2]float64 `gorm:"serializer:json;type:jsonb"` // which seconds of the sound
	Heard     [][2]float64 `gorm:"serializer:json;type:jsonb"` // which ones came out of the speakers: only our page tells
	FirstAt   time.Time
	LastAt    time.Time `gorm:"index"`
}

// ForecastConfig is what the station chose about the forecast of its listeners.
type ForecastConfig struct {
	Notice  bool   `json:"notice"`  // write when far fewer people than usual listen
	Country string `json:"country"` // whose holidays count. Empty: the one of the time zone. "-": none
}

const (
	SwapClock    = "clock"
	SwapPlaylist = "playlist"
	SwapJingle   = "jingle"
)

// Swap is the experiment going on: on alternate days B takes the place of A. Nothing of what people set up is changed, so when it is
// over, or stopped, the programme is the one of before.
type Swap struct {
	ID     uint   `json:"id"` // of the experiment
	Kind   string `json:"kind"`
	A      uint   `json:"a"` // 0: nothing, for a clock that is there only on the days of B
	B      uint   `json:"b"`
	Start  string `json:"start"` // the first day
	Days   int    `json:"days"`
	BFirst bool   `json:"b_first"`
}

// Day counts from the first one, by the clock of the station. Before and after it is -1.
func (x *Swap) Day(local time.Time) int {
	if x == nil {
		return -1
	}
	start, err := time.Parse(time.DateOnly, x.Start)
	if err != nil {
		return -1
	}
	y, m, d := local.Date()
	if n := int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Sub(start).Hours() / 24); n >= 0 && n < x.Days && !time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Before(start) {
		return n
	}
	return -1
}

// HasB tells which of the two a day belongs to.
func (x *Swap) HasB(day int) bool { return day%2 == 0 == x.BFirst }

// Turn gives who plays when it would be the turn of something: of the two of the experiment, the one of the day.
func (x *Swap) Turn(kind string, id uint, local time.Time) uint {
	if x == nil || x.Kind != kind || id == 0 || id != x.A && id != x.B {
		return id
	}
	switch d := x.Day(local); {
	case d < 0:
		return id
	case x.HasB(d):
		return x.B
	}
	return x.A
}

// Experiment compares two versions of one thing, on alternate days.
type Experiment struct {
	ID        uint            `gorm:"primaryKey" json:"id"`
	StationID uint            `gorm:"index" json:"-"`
	Name      string          `json:"name"`
	Swap      Swap            `gorm:"serializer:json;type:jsonb" json:"swap"`
	AName     string          `json:"a_name"` // as they were called then
	BName     string          `json:"b_name"`
	State     string          `json:"state"` // running, done, stopped
	Results   []ExperimentDay `gorm:"serializer:json;type:jsonb" json:"-"`
	EndedAt   *time.Time      `json:"ended_at"`
	CreatedAt time.Time       `json:"created_at"`
}

// ExperimentDay is how many people stayed on a day, while what is compared was on.
type ExperimentDay struct {
	Day     int     `json:"day"`
	B       bool    `json:"b"`
	Hours   float64 `json:"hours"` // of listening
	Left    int     `json:"left"`
	Minutes int     `json:"minutes"` // on air
}
