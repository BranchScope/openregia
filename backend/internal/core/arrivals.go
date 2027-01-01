package core

import (
	"errors"
	"math"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"openregia/internal/elsewhere"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// What another program knew about the music: playlists, times, jingles and cue points. The music itself has to be in the library
// already. First the station sees what was found, and only then it says what to bring in: until then it stays here, in memory.

const arrivalFor = time.Hour

type arrivals struct {
	mu      sync.Mutex
	list    map[uint]*arrival // one for each station
	reading sync.Mutex        // one at a time: the files may be big
}

type arrival struct {
	token string
	found *elsewhere.Found
	where []uint    // for each track, the one of the library. 0: it is not there
	long  []float64 // and how long that is
}

// ArrivalList is a list that could become a playlist.
type ArrivalList struct {
	Name    string               `json:"name"`
	Kind    string               `json:"kind"`
	Jingles bool                 `json:"jingles"`
	On      bool                 `json:"on"`
	Hourly  bool                 `json:"hourly"`
	Minute  int                  `json:"minute"`
	Tracks  int                  `json:"tracks"`
	Here    int                  `json:"here"`
	Taken   bool                 `json:"taken"` // a playlist with this name is there already
	Slots   []model.ScheduleItem `json:"slots"`
}

type Arrival struct {
	Token   string        `json:"token"`
	Program string        `json:"program"`
	Tracks  int           `json:"tracks"`
	Here    int           `json:"here"`
	Missing []string      `json:"missing"` // the first ones
	Points  int           `json:"points"`  // tracks with cue points, among those that are here
	Lists   []ArrivalList `json:"lists"`
	Notes   []string      `json:"notes"`
}

// shelf finds the tracks of a library from the address they had somewhere else.
type shelf struct {
	byName map[string][]*model.Media
	bySong map[string]*model.Media
}

func (a *App) shelf(storage uint) *shelf {
	var ms []*model.Media
	a.DB.Select("id", "path", "song_id", "length").Where("storage_id = ?", storage).Find(&ms)
	f := &shelf{map[string][]*model.Media{}, map[string]*model.Media{}}
	for _, m := range ms {
		k := strings.ToLower(path.Base(m.Path))
		f.byName[k] = append(f.byName[k], m)
		f.bySong[m.SongID] = m
	}
	return f
}

// find looks for the same file in the folders that look most alike, then for the same artist and title. Two that are as good as each
// other are told apart by how long they are; if not even that helps, it is nil.
func (f *shelf) find(raw, artist, title string, length float64) *model.Media {
	var best []*model.Media
	score := 0
	names := []string{raw} // the path may contain a real "%" or be encoded
	if u, err := url.PathUnescape(raw); err == nil && u != raw {
		names = append(names, u)
	}
	for _, name := range names {
		for _, m := range f.byName[strings.ToLower(path.Base(name))] {
			if n := commonTail(name, m.Path); n > score {
				best, score = []*model.Media{m}, n
			} else if n == score && m.ID != best[0].ID {
				best = append(best, m)
			}
		}
	}
	song := (*model.Media)(nil)
	if title != "" {
		song = f.bySong[SongID(artist, title)]
	}
	switch len(best) {
	case 0:
		return song
	case 1:
		return best[0]
	}
	one := (*model.Media)(nil)
	for _, m := range best {
		if m == song {
			return m
		}
		if length > 0 && math.Abs(m.Length-length) < 1.5 {
			if one != nil {
				return nil
			}
			one = m
		}
	}
	return one
}

func commonTail(a, b string) int {
	x, y := strings.Split(strings.ToLower(a), "/"), strings.Split(strings.ToLower(b), "/")
	n := 0
	for i, j := len(x)-1, len(y)-1; i >= 0 && j >= 0 && x[i] == y[j]; i, j = i-1, j-1 {
		n++
	}
	return n
}

// FindTrack is for a list that arrives as a text.
func (a *App) FindTrack(storage uint) func(raw, artist, title string) uint {
	f := a.shelf(storage)
	return func(raw, artist, title string) uint {
		if m := f.find(raw, artist, title, 0); m != nil {
			return m.ID
		}
		return 0
	}
}

// ReadArrival looks at the files of another program, and keeps what it understood for an hour.
func (e *Engine) ReadArrival(files []elsewhere.File) (*Arrival, error) {
	a := e.app
	if !a.coming.reading.TryLock() {
		return nil, i18n.Err("another_import_is_being_read")
	}
	defer a.coming.reading.Unlock()
	found, err := elsewhere.Read(files, time.Now().In(e.Loc()).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	if len(found.Tracks) == 0 && len(found.Notes) == 0 {
		return nil, i18n.Err("nothing_to_bring_in")
	}
	st := e.Station()
	f := a.shelf(st.MediaStorageID)
	x := &arrival{token: Token(16), found: found, where: make([]uint, len(found.Tracks)), long: make([]float64, len(found.Tracks))}
	out := &Arrival{Token: x.token, Program: found.Program, Missing: []string{}, Lists: []ArrivalList{}, Notes: append([]string{}, found.Notes...)}
	seen := map[string]bool{}
	for i := range found.Tracks {
		t := &found.Tracks[i]
		t.Title, t.Artist = Clean(t.Title), Clean(t.Artist)
		m := f.find(t.Path, t.Artist, t.Title, t.Length)
		if first := !seen[t.Path]; first {
			seen[t.Path] = true
			out.Tracks++
			if m != nil {
				out.Here++
			} else if len(out.Missing) < 200 {
				out.Missing = append(out.Missing, Clip(Clean(t.Path), 300))
			}
		}
		if m == nil {
			continue
		}
		x.where[i], x.long[i] = m.ID, m.Length
		if t.Cued() && sameLength(t.Length, m.Length) {
			out.Points++
		}
	}
	var names []string
	a.DB.Model(&model.Playlist{}).Where("station_id = ?", st.ID).Pluck("name", &names)
	taken := map[string]bool{}
	for _, n := range names {
		taken[strings.ToLower(n)] = true
	}
	for i := range found.Lists {
		l := &found.Lists[i]
		l.Name = Clip(OneLine(l.Name), 120)
		y := ArrivalList{Name: l.Name, Kind: l.Kind, Jingles: l.Jingles, On: l.On, Hourly: l.Hourly, Minute: l.Minute, Tracks: len(l.Tracks), Taken: taken[strings.ToLower(l.Name)], Slots: x.slots(l)}
		for _, t := range l.Tracks {
			if x.where[t] != 0 {
				y.Here++
			}
		}
		out.Lists = append(out.Lists, y)
	}
	a.coming.mu.Lock()
	if a.coming.list == nil {
		a.coming.list = map[uint]*arrival{}
	}
	a.coming.list[st.ID] = x
	a.coming.mu.Unlock()
	time.AfterFunc(arrivalFor, func() { a.forgetArrival(st.ID, x.token) })
	return out, nil
}

func (a *App) forgetArrival(station uint, token string) {
	a.coming.mu.Lock()
	defer a.coming.mu.Unlock()
	if x := a.coming.list[station]; x != nil && x.token == token {
		delete(a.coming.list, station)
	}
}

// sameLength: otherwise it is another version of the track, and its points would be wrong.
func sameLength(a, b float64) bool { return a <= 0 || b <= 0 || math.Abs(a-b) < 2 }

// slots are the times as they are said here. A list that plays once has the room it needs, and a little more.
func (x *arrival) slots(l *elsewhere.List) []model.ScheduleItem {
	out := []model.ScheduleItem{}
	long := 0.0
	for _, t := range l.Tracks {
		if x.where[t] != 0 {
			long += x.long[t]
		}
	}
	room := min(max(int(math.Ceil(long*1.05/60/5))*5, 15), 23*60)
	for _, s := range l.Slots {
		y := model.ScheduleItem{StartTime: s.Start, EndTime: s.End, Days: s.Days, StartDate: s.Date, EndDate: s.Date}
		if y.Days == nil {
			y.Days = []int{}
		}
		if !l.Hourly {
			at := (s.Start/100*60 + s.Start%100 + room) % (24 * 60)
			y.EndTime, y.LoopOnce = at/60*100+at%60, true
		} else if s.Start == 0 && s.End == 2359 && len(s.Days) == 0 && s.Date == "" {
			continue // always
		}
		out = append(out, y)
	}
	return out
}

// ArrivalChoice is what the station wants of it.
type ArrivalChoice struct {
	Token   string `json:"token"`
	Lists   []int  `json:"lists"`
	On      bool   `json:"on"`     // those that were playing there play here too, right away
	Points  bool   `json:"points"` // the cue points
	Replace bool   `json:"replace"`
}

var ErrArrivalGone = errors.New("gone")

// BringIn makes the playlists and puts the cue points. a is the one of the request, so it is all one change.
func (a *App) BringIn(st *model.Station, in *ArrivalChoice, colors []string) (lists, points int, err error) {
	a.coming.mu.Lock()
	x := a.coming.list[st.ID]
	a.coming.mu.Unlock()
	if x == nil || x.token != in.Token {
		return 0, 0, ErrArrivalGone
	}
	seen := map[int]bool{}
	for _, i := range in.Lists {
		if i < 0 || i >= len(x.found.Lists) || seen[i] {
			continue
		}
		seen[i] = true
		l := &x.found.Lists[i]
		var ids []uint
		for _, t := range l.Tracks {
			if id := x.where[t]; id != 0 {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		p := &model.Playlist{StationID: st.ID, Name: l.Name, Color: colors[lists%len(colors)], IsEnabled: in.On && l.On, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, PerSongs: 5, PerMinutes: 30,
			PerHourMinute: l.Minute, IsJingle: l.Jingles, AvoidDuplicates: !l.Jingles, Interrupt: l.Cuts, InRequests: !l.Jingles, InOnDemand: !l.Jingles, RemoteType: "stream", RemoteBuffer: 10, CreatedAt: time.Now(), Schedule: x.slots(l)}
		switch {
		case l.Hourly:
			p.Type = model.PlaylistPerHour
		case l.Jingles:
			p.Type = model.PlaylistPerSongs
		}
		if l.Ordered {
			p.Order = model.OrderSequential
		}
		if err := a.DB.Create(p).Error; err != nil {
			return lists, points, err
		}
		a.AddToPlaylist(p.ID, ids, false)
		lists++
	}
	if in.Points {
		points, err = a.bringPoints(x, in.Replace)
	}
	if err == nil {
		a.forgetArrival(st.ID, x.token)
	}
	return lists, points, err
}

func (a *App) bringPoints(x *arrival, replace bool) (int, error) {
	n, done := 0, map[uint]bool{}
	for i, t := range x.found.Tracks {
		id := x.where[i]
		if id == 0 || done[id] || !t.Cued() || !sameLength(t.Length, x.long[i]) {
			continue
		}
		done[id] = true
		set := points(&t, x.long[i])
		if len(set) == 0 {
			continue
		}
		q := a.DB.Model(&model.Media{}).Where("id = ?", id)
		if !replace { // what somebody has put by hand here is worth more
			q = q.Where("cue_in IS NULL AND cue_out IS NULL AND start_next IS NULL AND vocals IS NULL")
		}
		r := q.Updates(set)
		if r.Error != nil {
			return n, r.Error
		}
		n += int(r.RowsAffected)
	}
	return n, nil
}

// points keeps the ones that make sense in a track this long.
func points(t *elsewhere.Track, long float64) map[string]any {
	in, out := 0.0, long
	set := map[string]any{}
	if v := t.CueIn; v != nil && *v > 0 && (long <= 0 || *v < long-1) {
		in, set["cue_in"] = *v, *v
	}
	if v := t.CueOut; v != nil && *v > in+1 && (long <= 0 || *v <= long+0.1) {
		out, set["cue_out"] = *v, *v
	}
	if v := t.StartNext; v != nil && *v > in && (out <= 0 || *v < out) {
		set["start_next"] = *v
	}
	if v := t.Vocals; v != nil && *v >= in && (out <= 0 || *v < out) {
		set["vocals"] = *v
	}
	return set
}
