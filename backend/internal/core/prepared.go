package core

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// A show recorded in pieces. The voices come from the phone of who talks, one by one; the tracks are those of the library. Here
// they become one file, and when it goes on air each track enters the history at its moment, as if it had been played by itself.

const (
	PreparedDir  = "Recorded shows" // in the music of the station
	PreparedMost = 200              // pieces
	preparedLong = 6 * time.Hour
	TalkMost     = 20 * time.Minute // in one go

	// The same numbers are in frontend/src/lib/pieces.ts: what people hear in advance is what goes on air.
	underVoice = 0.2 // a track while somebody talks
	duckIn     = 0.4 // seconds to go down
	duckOut    = 1.5 // to come back, with the last words
)

func (a *App) talkDir(id uint) string { return a.Path("pieces", utoa(id)) }

// TalkFile is a voice of a show. The key has been checked by who calls.
func (a *App) TalkFile(id uint, key string) string { return filepath.Join(a.talkDir(id), key+".flac") }

// AddTalk keeps what a phone recorded, a little more even than it was, and measures it.
func (a *App) AddTalk(p *model.PreparedShow, key, tmp string) (model.ShowPiece, error) {
	x, err := a.keepTalk(p.StationID, a.TalkFile(p.ID, key), tmp)
	x.Key = key
	return x, err
}

// keepTalk does it for a voice that goes anywhere.
func (a *App) keepTalk(station uint, to, tmp string) (x model.ShowPiece, err error) {
	if i, err := audio.Probe(tmp); err != nil {
		return x, i18n.Err("the_recording_cant_be_read")
	} else if i.Duration > TalkMost.Seconds()+5 {
		return x, i18n.Err("talk_for_n_minutes_at_most", "n", int(TalkMost.Minutes()))
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return x, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	out := to + ".new.flac"
	defer os.Remove(out)
	if b, err := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y"}, audio.In(tmp), []string{"-vn", "-map_metadata", "-1", "-ac", "1", "-af", "aresample=async=1:first_pts=0,highpass=f=70,acompressor=threshold=-21dB:ratio=2.5:attack=6:release=180", "-ar", a.Engine(p.StationID).hz().String(), "-sample_fmt", "s16", out})...).CombinedOutput(); err != nil {
		slog.Warn("a voice could not be read", "show", p.ID, "error", err, "said", string(b))
	if b, err := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y"}, audio.In(tmp), []string{"-vn", "-map_metadata", "-1", "-ac", "1", "-af", "aresample=async=1:first_pts=0,highpass=f=70,acompressor=threshold=-21dB:ratio=2.5:attack=6:release=180", "-ar", strconv.Itoa(showRate), "-sample_fmt", "s16", out})...).CombinedOutput(); err != nil {
		slog.Warn("a voice could not be read", "station", station, "error", err, "said", string(b))
		return x, i18n.Err("the_recording_cant_be_read")
	}
	i, err := audio.Probe(out)
	if err != nil {
		return x, err
	}
	m, err := audio.Analyze(out, i.Duration)
	if err != nil {
		return x, err
	}
	if !(m.Loudness > -65) || m.CueOut-m.CueIn < 0.3 {
		return x, i18n.Err("nothing_is_heard_in_this_recording")
	}
	x.From = max(0, m.CueIn-0.05)
	x.Length = min(i.Duration, m.CueOut+0.15) - x.From
	x.Gain = min(showTarget(a.Engine(station).Station().Broadcast)-m.Loudness, 30)
	return x, os.Rename(out, to)
}

// showTarget is how loud everything in a show is, even where the station leaves the tracks as they are.
func showTarget(b model.BroadcastConfig) float64 {
	if b.LoudnessTarget == 0 {
		return -16
	}
	return b.LoudnessTarget
}

// LayOut puts every piece at its moment, and tells how long it all is. cross is how long two tracks play together when nobody
// talks between them.
func LayOut(l []model.ShowPiece, cross float64) float64 {
	end := 0.0
	for i := range l {
		x := &l[i]
		at := end
		if i > 0 {
			switch p := l[i-1]; {
			case x.Talk() && !p.Talk():
				at -= min(x.Over, p.Length)
			case p.Talk() && !x.Talk():
				at -= min(p.Under, p.Length)
			case !x.Talk():
				at -= min(cross, x.Length/3, p.Length/3)
			}
			at = max(at, l[i-1].At)
		}
		x.At = at
		end = max(end, at+x.Length)
	}
	return end
}

// showClip is a piece while the show is being put together. Everything is in frames.
type showClip struct {
	at, end int64
	in, out int64 // how long it takes to come and to go
	talk    bool
	open    func(ctx context.Context) (io.Reader, func(), error)

	r    *bufio.Reader
	shut func()
}

// arrange tells how each piece of a show that has been laid out comes and goes.
func arrange(l []model.ShowPiece, hz float64) []*showClip {
	f := func(s float64) int64 { return int64(math.Round(s * hz)) }
	out := make([]*showClip, len(l))
	for i, x := range l {
		c := &showClip{at: f(x.At), end: f(x.At + x.Length), talk: x.Talk(), in: f(0.01), out: f(0.01)}
		if !c.talk {
			if i > 0 {
				c.in = max(f(0.05), f(l[i-1].At+l[i-1].Length)-c.at)
				if l[i-1].Talk() {
					c.in = f(0.5)
				}
			}
			for _, n := range l[i+1:] { // the next track may come while this one still plays, with or without a voice in the middle
				if !n.Talk() {
					c.out = max(c.out, c.end-f(n.At))
					break
				}
			}
		}
		out[i] = c
	}
	return out
}

// ducked is how loud the tracks are at a moment, because of who talks.
func ducked(talks [][2]int64, at int64, hz float64) float64 {
	g := 1.0
	in, out := int64(duckIn*hz), int64(duckOut*hz)
	for _, t := range talks {
		switch {
		case at < t[0]-in/2 || at > t[1]+out/3:
		case at < t[0]+in/2:
			g = min(g, 1-(1-underVoice)*float64(at-t[0]+in/2)/float64(in))
		case at > t[1]-out*2/3:
			g = min(g, underVoice+(1-underVoice)*float64(at-t[1]+out*2/3)/float64(out))
		default:
			g = underVoice
		}
	}
	return g
}

// mixPieces writes the whole show as stereo floats.
func mixPieces(ctx context.Context, w io.Writer, list []*showClip, hz int, told func(done, of int64)) error {
	var end int64
	var talks [][2]int64
	for _, c := range list {
		end = max(end, c.end)
		if c.talk {
			talks = append(talks, [2]int64{c.at, c.end})
		}
	}
	defer func() {
		for _, c := range list {
			if c.shut != nil {
				c.shut()
			}
		}
	}()
	const block = 4096
	raw, sum, out := make([]byte, block*8), make([]float32, block*2), make([]byte, block*8)
	for pos := int64(0); pos < end; pos += block {
		clear(sum)
		for _, c := range list {
			from, to := max(c.at, pos), min(c.end, pos+block)
			if from >= to {
				if c.r != nil && c.end <= pos {
					c.shut()
					c.r, c.shut = nil, nil
				}
				continue
			}
			if c.r == nil {
				r, shut, err := c.open(ctx)
				if err != nil {
					return err
				}
				c.r, c.shut = bufio.NewReaderSize(r, 1<<16), shut
			}
			b := raw[:(to-from)*8]
			n, err := io.ReadFull(c.r, b)
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return err
			}
			clear(b[n:])
			for at := from; at < to; at++ {
				g := 1.0
				if d := at - c.at; d < c.in {
					g = math.Sin(math.Pi / 2 * float64(d) / float64(c.in))
				}
				if d := c.end - at; d < c.out {
					g *= math.Sin(math.Pi / 2 * float64(d) / float64(c.out))
				}
				if !c.talk {
					g *= ducked(talks, at, float64(hz))
				}
				i, k := (at-from)*8, (at-pos)*2
				sum[k] += float32(g) * math.Float32frombits(binary.LittleEndian.Uint32(b[i:]))
				sum[k+1] += float32(g) * math.Float32frombits(binary.LittleEndian.Uint32(b[i+4:]))
			}
		}
		n := min(end-pos, block)
		for i, v := range sum[:n*2] {
			binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(v))
		}
		if _, err := w.Write(out[:n*8]); err != nil {
			return err
		}
		if told != nil {
			told(pos+n, end)
		}
	}
	return nil
}

var makingShow sync.Mutex

// makeShows does those that wait, and those that a restart interrupted, one at a time.
func (a *App) makeShows() {
	makingShow.Lock()
	defer makingShow.Unlock()
	for a.ctx.Err() == nil {
		var p model.PreparedShow
		if a.DB.Where("state IN ('waiting', 'making')").Order("air_at NULLS LAST, id").Limit(1).Find(&p).RowsAffected == 0 {
			return
		}
		err := a.makeShow(&p)
		if a.ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("a show in pieces could not be put together", "show", p.ID, "error", err)
			a.DB.Model(&p).Updates(map[string]any{"state": "failed", "error": i18n.Pack(err), "air_at": nil})
		}
		a.Bus.Publish(p.StationID, "prepared", map[string]uint{"id": p.ID}, false)
	}
}

// MakeShow asks for it.
func (a *App) MakeShow(p *model.PreparedShow) error {
	p.State, p.Progress, p.Error, p.Changed = "waiting", 0, "", false
	err := a.DB.Model(p).Select("State", "Progress", "Error", "Changed", "AirAt").Updates(p).Error
	go a.makeShows()
	return err
}

func (a *App) makeShow(p *model.PreparedShow) error {
	if len(p.Pieces) == 0 {
		return i18n.Err("put_something_in_the_show")
	}
	a.DB.Model(p).Update("state", "making")
	ctx, cancel := context.WithTimeout(audio.Behind(a.ctx), 2*time.Hour)
	defer cancel()
	e := a.Engine(p.StationID)
	st := e.Station()
	b := st.Broadcast
	made := slices.Clone(p.Pieces)
	from := make([]func(context.Context) (io.Reader, func(), error), len(made))
	for i := range made {
		x := &made[i]
		file, db := a.TalkFile(p.ID, x.Key), x.Gain
		if !x.Talk() {
			var m model.Media
			if a.DB.Where("storage_id = ?", st.MediaStorageID).First(&m, x.MediaID).Error != nil {
				return i18n.Err("title_is_not_in_your_music_anymore", "title", x.Title)
			}
			d, err := a.Driver(m.StorageID)
			if err != nil {
				return err
			}
			if file, err = fetch(d, m.Path, 10*time.Minute); err != nil {
				return i18n.Err("title_cannot_be_read", "title", x.Title)
			}
			x.From, x.Length, db = e.Heard(&m)
			x.Title, x.Artist = m.Title, m.Artist
		} else if _, err := os.Stat(file); err != nil {
			return i18n.Err("a_voice_is_missing_record_it_again")
		}
		at, long := x.From, x.Length
		from[i] = func(ctx context.Context) (io.Reader, func(), error) {
			return pieceSound(ctx, file, b.Hz(), at, long, db)
		}
	}
	cross := 0.0
	if b.CrossfadeType != "none" {
		cross = b.CrossfadeSeconds
	}
	long := LayOut(made, cross)
	if long > preparedLong.Seconds() {
		return i18n.Err("a_show_lasts_n_hours_at_most", "n", int(preparedLong.Hours()))
	}
	list := arrange(made, float64(b.Hz()))
	for i := range list {
		list[i].open = from[i]
	}
	tmp := a.Path("tmp", "prepared-"+Token(8)+".mp3")
	defer os.Remove(tmp)
	if err := a.encodeShow(ctx, tmp, list, b.Hz(), func(done, of int64) {
		if n := int(done * 100 / of); n >= p.Progress+4 {
			p.Progress = n
			a.DB.Model(p).Update("progress", n)
			a.Bus.Publish(p.StationID, "prepared", map[string]uint{"id": p.ID}, false)
		}
	}); err != nil {
		return err
	}
	m, err := a.keepShowFile(p, &st, tmp)
	if err != nil {
		return err
	}
	// Somebody may have moved it, or deleted it, while it was being made.
	var now model.PreparedShow
	if a.DB.First(&now, p.ID).Error != nil {
		return nil
	}
	if now.AirAt != nil && now.AirAt.Before(time.Now()) {
		err = i18n.Err("it_was_ready_too_late")
		now.AirAt = nil
	}
	now.State, now.Error, now.Progress, now.Made, now.Length, now.MediaID = "ready", "", 100, made, long, &m.ID
	if err != nil {
		now.Error = i18n.Pack(err)
	}
	if err := a.AirShow(&now); err != nil { // first: who reads that it is ready also reads when it goes on air
		return err
	}
	if err := a.DB.Model(&now).Select("State", "Error", "Progress", "Made", "Length", "MediaID", "AirAt").Updates(&now).Error; err != nil {
		return err
	}
	e.logf("The show %q is ready: %s", now.Title, time.Duration(long*float64(time.Second)).Round(time.Second))
	return nil
}

// pieceSound decodes a part of a file, at a volume.
func pieceSound(ctx context.Context, file string, hz int, from, long, db float64) (io.Reader, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-ss", fmt.Sprintf("%.3f", from), "-t", fmt.Sprintf("%.3f", long)}, audio.In(file), []string{"-vn", "-af", fmt.Sprintf("volume=%.2fdB", db), "-ar", strconv.Itoa(hz), "-ac", "2", "-f", "f32le", "-"})...)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return out, func() { cancel(); _ = cmd.Wait() }, nil
}

func (a *App) encodeShow(ctx context.Context, to string, list []*showClip, hz int, told func(done, of int64)) error {
	cmd := audio.Command(ctx, "ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ar", strconv.Itoa(hz), "-ac", "2", "-i", "pipe:0", "-af", "alimiter=limit=0.89:level=false:attack=3:release=60", "-c:a", "libmp3lame", "-b:a", "320k", to)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	var said strings.Builder
	cmd.Stderr = &said
	if err := cmd.Start(); err != nil {
		return err
	}
	w := bufio.NewWriterSize(in, 1<<18)
	err = errors.Join(mixPieces(ctx, w, list, hz, told), w.Flush(), in.Close())
	if e := cmd.Wait(); e != nil {
		err = errors.Join(err, e, errors.New(said.String()))
	}
	return err
}

// keepShowFile puts the show with the music, in the place of the one before.
func (a *App) keepShowFile(p *model.PreparedShow, st *model.Station, tmp string) (*model.Media, error) {
	d, err := a.Driver(st.MediaStorageID)
	if err != nil {
		return nil, err
	}
	var old model.Media
	dst := ""
	if p.MediaID != nil && a.DB.Where("storage_id = ?", st.MediaStorageID).First(&old, *p.MediaID).Error == nil {
		dst = old.Path
	} else if dst, err = FreeName(d, path.Join(PreparedDir, SafeName(p.Title)+".mp3")); err != nil {
		return nil, err
	}
	m, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
	if err != nil {
		return nil, err
	}
	zero := 0.0
	m.Title, m.Artist, m.Artists = p.Title, p.By, []string{p.By}
	m.SongID, m.CueIn, m.CueOut = SongID(m.Artist, m.Title), &zero, &m.Length // its silences are wanted
	return m, a.DB.Model(m).Select("Title", "Artist", "Artists", "SongID", "CueIn", "CueOut").Updates(m).Error
}

// AirShow writes in the schedule when a show that is ready goes on air, or takes it away from there. It is a playlist like any
// other: so the calendar, the rehearsal and the statistics know it.
func (a *App) AirShow(p *model.PreparedShow) error {
	var pl model.Playlist
	have := p.PlaylistID != nil && a.DB.Where("station_id = ?", p.StationID).First(&pl, *p.PlaylistID).Error == nil
	if p.AirAt == nil || p.MediaID == nil {
		if have {
			a.DB.Where("playlist_id = ?", pl.ID).Delete(&model.ScheduleItem{})
			a.DB.Model(&pl).Update("is_enabled", false) // without times it would play at any hour
			a.Engine(p.StationID).MarkDirty()
		}
		return nil
	}
	if !have {
		pl = model.Playlist{StationID: p.StationID, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Color: "#7a5195", Weight: 25, PerSongs: 5, PerMinutes: 30, Interrupt: true, CreatedAt: time.Now()}
	}
	pl.Name, pl.IsEnabled = p.Title, true
	if err := a.DB.Omit("Schedule", "Folders").Save(&pl).Error; err != nil {
		return err
	}
	from := p.AirAt.In(a.Engine(p.StationID).Loc())
	to := from.Add(time.Duration(p.Length*float64(time.Second)) + 59*time.Second)
	day := from.Format("2006-01-02")
	a.DB.Where("playlist_id = ?", pl.ID).Delete(&model.ScheduleItem{})
	a.DB.Where("playlist_id = ?", pl.ID).Delete(&model.PlaylistMedia{})
	if err := errors.Join(
		a.DB.Create(&model.PlaylistMedia{PlaylistID: pl.ID, MediaID: *p.MediaID, Pending: true}).Error,
		a.DB.Create(&model.ScheduleItem{PlaylistID: &pl.ID, StartTime: from.Hour()*100 + from.Minute(), EndTime: to.Hour()*100 + to.Minute(), StartDate: day, EndDate: day, Days: []int{}, LoopOnce: true}).Error,
		a.DB.Model(p).Updates(map[string]any{"playlist_id": pl.ID, "aired_at": nil}).Error); err != nil {
		return err
	}
	a.ResetPlaylist(&pl)
	return nil
}

// DropShow deletes the voices of a show. The file that was made stays with the music.
func (a *App) DropShow(p *model.PreparedShow) error {
	if err := a.DB.Delete(p).Error; err != nil {
		return err
	}
	if p.PlaylistID != nil && p.AiredAt == nil { // it was still to come
		a.DB.Where("playlist_id = ?", *p.PlaylistID).Delete(&model.ScheduleItem{})
		a.DB.Where("station_id = ?", p.StationID).Delete(&model.Playlist{}, *p.PlaylistID)
		a.Engine(p.StationID).MarkDirty()
	}
	a.discardLocal(a.talkDir(p.ID))
	return nil
}

// tendShows deletes the voices that were recorded again, once nobody can ask for them back.
func (a *App) tendShows() {
	dirs, err := os.ReadDir(a.Path("pieces"))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	for _, d := range dirs {
		var p model.PreparedShow
		id, _ := strconv.ParseUint(d.Name(), 10, 0)
		if r := a.DB.Limit(1).Find(&p, id); r.Error != nil {
			return
		}
		files, _ := os.ReadDir(a.Path("pieces", d.Name()))
		for _, f := range files {
			key := strings.TrimSuffix(f.Name(), ".flac")
			if fi, err := f.Info(); err == nil && time.Since(fi.ModTime()) > changesDays*24*time.Hour && !slices.ContainsFunc(p.Pieces, func(x model.ShowPiece) bool { return x.Key == key }) {
				_ = os.Remove(a.Path("pieces", d.Name(), f.Name()))
			}
		}
		_ = os.Remove(a.Path("pieces", d.Name())) // only if it is empty
	}
}

// ---------------------------------------------------------------- on air

// Pieces says that what is on air is part of a show recorded in pieces.
type Pieces struct {
	ID     uint      `json:"id"`
	Title  string    `json:"title"`
	Begun  time.Time `json:"begun"`
	Length float64   `json:"length"`
	N      int       `json:"n"` // which one

	list []model.ShowPiece
	told int // the last one the players know about, plus one
}

// openShow is for when the file of a show begins: on air there is its first piece.
func (e *Engine) openShow(o *OnAir) {
	var p model.PreparedShow
	if e.app.DB.Where("station_id = ? AND media_id = ?", e.id, *o.MediaID).Limit(1).Find(&p).RowsAffected == 0 || len(p.Made) == 0 {
		return
	}
	if o.StartedAt.IsZero() {
		o.StartedAt = time.Now()
	}
	e.app.DB.Model(&p).UpdateColumn("aired_at", o.StartedAt)
	o.Show = &Pieces{ID: p.ID, Title: p.Title, Begun: o.StartedAt, Length: o.Duration, list: p.Made}
	e.onPiece(o, 0)
}

// onPiece turns what is on air into one of the pieces.
func (e *Engine) onPiece(o *OnAir, n int) {
	x := o.Show.list[n]
	o.Show.N = n
	o.StartedAt, o.Duration = o.Show.Begun.Add(time.Duration(x.At*float64(time.Second))), x.Length
	if x.Talk() {
		var by string
		e.app.DB.Model(&model.PreparedShow{}).Where("id = ?", o.Show.ID).Pluck("by", &by)
		o.MediaID, o.Title, o.Artist, o.Album = nil, o.Show.Title, by, ""
	} else {
		id := x.MediaID
		o.MediaID, o.Title, o.Artist = &id, x.Title, x.Artist
		e.app.DB.Model(&model.Media{}).Where("id = ?", id).Pluck("album", &o.Album)
	}
	o.SongID = SongID(o.Artist, o.Title)
}

// turnPiece goes on to the next piece when its moment comes. It is asked every second.
func (e *Engine) turnPiece(now time.Time) {
	if e.isLive() {
		return
	}
	e.mu.Lock()
	o := e.now
	if o == nil || o.Show == nil {
		e.mu.Unlock()
		return
	}
	s := o.Show
	if s.list == nil { // the program began again in the middle
		var p model.PreparedShow
		if e.app.DB.Limit(1).Find(&p, s.ID).RowsAffected == 0 || len(p.Made) <= s.N {
			o.Show = nil
			e.mu.Unlock()
			return
		}
		s.list = p.Made
	}
	n, turned := s.N, false
	for pos := now.Sub(s.Begun).Seconds(); n+1 < len(s.list) && s.list[n+1].At <= pos; n++ {
	}
	if n != s.N {
		next := *o
		e.onPiece(&next, n)
		e.startSong(&next)
		o, turned = &next, true
	}
	tell := s.told != n+1
	s.told = n + 1
	e.mu.Unlock()
	if tell { // a player shows the title that arrives with the sound
		b, _ := json.Marshal(map[string]string{"title": o.Title, "artist": o.Artist, "album": o.Album, "openregia_qid": utoa(o.QID)})
		_, _ = e.command("openregia.piece " + OneLine(string(b)))
	}
	if turned {
		e.announceSong()
	}
}

// ends is when what is on air will be over.
func (o *OnAir) ends() time.Time {
	if o.Show != nil {
		return o.Show.Begun.Add(time.Duration(o.Show.Length * float64(time.Second)))
	}
	return o.StartedAt.Add(time.Duration(o.Duration * float64(time.Second)))
}

// Heard tells what is heard of a track in a show: from where, for how long, and how much louder or softer than its file.
func (e *Engine) Heard(m *model.Media) (from, long, db float64) {
	b := e.Station().Broadcast
	b.LoudnessEnabled, b.LoudnessTarget = true, showTarget(b)
	in, out := cues(m, b)
	db, _ = gain(m, b)
	return in, out - in, db
}
