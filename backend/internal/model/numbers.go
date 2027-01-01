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
