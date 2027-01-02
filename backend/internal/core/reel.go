package core

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"openregia/internal/storage"
)

// The editing desk. The page only writes down what is heard, where and how loud; the files stay as they are, and the finished piece
// is put together here, from the files themselves.

const (
	ReelDir    = "Editing desk" // in the music of the station
	ReelTracks = 12
	ReelClips  = 600
	ReelLong   = 4 * 3600.0 // seconds
	reelAtOnce = 24         // sounds that play together
	takeLong   = 4 * time.Hour

	// The same numbers are in frontend/src/lib/reel.ts: what people hear while they edit is what comes out.
	reelGrid = 200   // points of the volume in a second
	reelEdge = 0.005 // a cut is never so sharp that it clicks
	reelGap  = 1.5   // voices closer than this keep the music down
)

func (a *App) reelDir(id uint) string { return a.Path("reels", utoa(id)) }

// ReelSound is a file of the desk. The key has been checked by who calls.
func (a *App) ReelSound(id uint, key string) string { return filepath.Join(a.reelDir(id), key+".flac") }

// AddReelSound keeps a voice recorded at the desk, made a little more even, or a file brought from a device, as it is.
func (a *App) AddReelSound(r *model.Reel, key, tmp string, voice bool) (float64, error) {
	if i, err := audio.Probe(tmp); err != nil {
		return 0, i18n.Err("the_recording_cant_be_read")
	} else if i.Duration > takeLong.Seconds()+5 {
		return 0, i18n.Err("a_sound_lasts_n_hours_at_most", "n", int(takeLong.Hours()))
	}
	to := a.ReelSound(r.ID, key)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Minute)
	defer cancel()
	out := to + ".new.flac"
	defer os.Remove(out)
	how := []string{"-ac", "2", "-af", "aresample=async=1:first_pts=0"}
	if voice {
		how = []string{"-ac", "1", "-af", "aresample=async=1:first_pts=0,highpass=f=70,acompressor=threshold=-21dB:ratio=2.5:attack=6:release=180"}
	}
	// FLAC because it can be entered at any sample, which is what an editing desk does all the time.
	if b, err := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y"}, audio.In(tmp), []string{"-vn", "-map", "0:a:0", "-map_metadata", "-1"}, how, []string{"-ar", a.Engine(r.StationID).hz().String(), "-sample_fmt", "s16", out})...).CombinedOutput(); err != nil {
		slog.Warn("a sound of the editing desk could not be read", "reel", r.ID, "error", err, "said", string(b))
		return 0, i18n.Err("the_recording_cant_be_read")
	}
	i, err := audio.Probe(out)
	if err != nil || i.Duration < 0.05 {
		return 0, i18n.Err("nothing_is_heard_in_this_recording")
	}
	return i.Duration, os.Rename(out, to)
}

var errReelSource = errors.New("this sound is not there any more")

// reelSource finds the file behind a clip, on this disk, and a name that changes when the file does.
func (a *App) reelSource(st *model.Station, reel uint, c *model.ReelClip) (file, name string, err error) {
	store, p := uint(0), ""
	switch {
	case c.MediaID != 0:
		var m model.Media
		if a.DB.Where("storage_id = ?", st.MediaStorageID).First(&m, c.MediaID).Error != nil {
			return "", "", errReelSource
		}
		store, p = m.StorageID, m.Path
	case c.Recording != 0:
		var l model.LiveSession
		if a.DB.Where("station_id = ?", st.ID).First(&l, c.Recording).Error != nil || l.RecordingPath == "" {
			return "", "", errReelSource
		}
		store, p = st.RecordingsStorageID, l.Sound()
	default:
		file = a.ReelSound(reel, c.Sound)
	}
	if p != "" {
		d, err := a.Driver(store)
		if err != nil {
			return "", "", err
		}
		if file, err = fetch(d, p, 10*time.Minute); err != nil {
			return "", "", errReelSource
		}
	}
	fi, err := os.Stat(file)
	if err != nil {
		return "", "", errReelSource
	}
	h := sha256.Sum256([]byte(fmt.Sprint(file, fi.Size(), fi.ModTime().UnixNano())))
	return file, hex.EncodeToString(h[:16]), nil
}

// ReelLook is what the page draws of a sound, and how much louder or softer it has to be.
type ReelLook struct {
	*audio.Look
	Level float64 `json:"level"`
	From  float64 `json:"from"` // what is heard of a track of the library, without its silences
	Until float64 `json:"until"`
}

var (
	drawing  sync.Map                 // name of the sound → its lock: two pages that ask for the same one wait for one reading
	lookTurn = make(chan struct{}, 2) // files being read
	cutTurn  = make(chan struct{}, 6) // pieces being cut
)

func (a *App) LookAtReel(ctx context.Context, st *model.Station, reel uint, c *model.ReelClip) (*ReelLook, error) {
	file, name, err := a.reelSource(st, reel, c)
	if err != nil {
		return nil, err
	}
	l, err := a.drawReel(ctx, file, name)
	if err != nil {
		return nil, err
	}
	out := &ReelLook{Look: l, Until: l.Length}
	if l.Loudness > -65 {
		out.Level = round2(max(-20, min(showTarget(st.Broadcast)-l.Loudness, 30)))
	}
	if c.MediaID != 0 {
		var m model.Media
		if a.DB.First(&m, c.MediaID).Error == nil {
			from, long, _ := a.Engine(st.ID).Heard(&m)
			if from < l.Length && long > 0 {
				out.From, out.Until = ms(from), ms(min(from+long, l.Length))
			}
		}
	}
	return out, nil
}

func (a *App) drawReel(ctx context.Context, file, name string) (*audio.Look, error) {
	p := a.Path("cache", "looks", name+".json")
	read := func() *audio.Look {
		var l audio.Look
		b, err := os.ReadFile(p)
		if err != nil || json.Unmarshal(b, &l) != nil || l.Rate == 0 {
			return nil
		}
		now := time.Now()
		_ = os.Chtimes(p, now, now) // tidyReels deletes those nobody looks at
		return &l
	}
	if l := read(); l != nil {
		return l, nil
	}
	mu, _ := drawing.LoadOrStore(name, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer func() { mu.(*sync.Mutex).Unlock(); drawing.Delete(name) }()
	if l := read(); l != nil {
		return l, nil
	}
	select {
	case lookTurn <- struct{}{}:
		defer func() { <-lookTurn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	l, err := audio.LookAt(ctx, file)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(l)
	if err == nil && os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		err = os.WriteFile(p, b, 0o644)
	}
	return l, err
}

// CutReel writes some seconds of a sound, for the page that plays them.
func (a *App) CutReel(ctx context.Context, w io.Writer, st *model.Station, reel uint, c *model.ReelClip, from, long float64, opus bool) error {
	file, _, err := a.reelSource(st, reel, c)
	if err != nil {
		return err
	}
	select {
	case cutTurn <- struct{}{}:
		defer func() { <-cutTurn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return audio.Piece(ctx, w, file, from, long, opus)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ms is the finest step of the desk: what is cut in two comes together again exactly.
func ms(v float64) float64 { return math.Round(v*1000) / 1000 }

// ---------------------------------------------------------------- how loud

// reelShape is how loud a clip is, moment by moment. The page does the same sums: see shape() in frontend/src/lib/reel.ts.
type reelShape struct {
	c        *model.ReelClip
	gain     float64 // the track's, the clip's and that of the whole piece
	in, out  float64
	under    bool
	talks    [][2]float64
	previous int // where in the line it was: time only goes forward
}

// reelTalks are the moments when somebody talks. Short pauses count too.
func reelTalks(r *model.Reel) [][2]float64 {
	var l [][2]float64
	for _, t := range r.Tracks {
		if t.Kind == "voice" && !t.Mute {
			for _, c := range t.Clips {
				l = append(l, [2]float64{c.At, c.At + c.Length})
			}
		}
	}
	slices.SortFunc(l, func(x, y [2]float64) int { return cmp.Compare(x[0], y[0]) })
	out := l[:0]
	for _, t := range l {
		if n := len(out) - 1; n >= 0 && t[0]-out[n][1] < reelGap {
			out[n][1] = max(out[n][1], t[1])
		} else {
			out = append(out, t)
		}
	}
	return out
}

// lowered is how loud the music is at a moment, because of who talks.
func lowered(talks [][2]float64, t float64) float64 {
	g := 1.0
	for _, x := range talks {
		if t < x[0]-duckIn/2 {
			break
		}
		up, full := max(x[0]+duckIn/2, x[1]-duckOut*2/3), x[1]+duckOut/3
		switch {
		case t > full:
		case t < x[0]+duckIn/2:
			g = min(g, 1-(1-underVoice)*(t-x[0]+duckIn/2)/duckIn)
		case t > up:
			g = min(g, underVoice+(1-underVoice)*(t-up)/(full-up))
		default:
			g = underVoice
		}
	}
	return max(underVoice, min(1, g))
}

// shapeOf prepares a clip. What goes on from another one without a hole has no edge in the middle.
func shapeOf(t *model.ReelTrack, c *model.ReelClip, talks [][2]float64, more float64) *reelShape {
	s := &reelShape{c: c, gain: math.Pow(10, (t.Gain+c.Gain+c.Level+more)/20), in: c.In, out: c.Out, under: t.Under, talks: talks}
	var before, after bool
	for i := range t.Clips {
		x := &t.Clips[i]
		if x.MediaID != c.MediaID || x.Recording != c.Recording || x.Sound != c.Sound || x.Gain != c.Gain || x.Key == c.Key {
			continue
		}
		before = before || x.Out == 0 && meets(x.At+x.Length, c.At) && meets(x.From+x.Length, c.From)
		after = after || x.In == 0 && meets(c.At+c.Length, x.At) && meets(c.From+c.Length, x.From)
	}
	if s.in == 0 && !before {
		s.in = reelEdge
	}
	if s.out == 0 && !after {
		s.out = reelEdge
	}
	return s
}

func meets(a, b float64) bool { return math.Abs(a-b) < 0.0015 }

// at is how loud it is d seconds after its beginning.
func (s *reelShape) at(d float64) float64 {
	g := s.gain
	if d < s.in {
		g *= math.Sin(math.Pi / 2 * max(0, d) / s.in)
	}
	if left := s.c.Length - d; left < s.out {
		g *= math.Sin(math.Pi / 2 * max(0, left) / s.out)
	}
	if l := s.c.Line; len(l) > 0 {
		t := s.c.From + d
		for s.previous < len(l) && l[s.previous].T <= t {
			s.previous++
		}
		switch i := s.previous; {
		case i == 0:
			g *= l[0].V
		case i == len(l):
			g *= l[i-1].V
		default:
			g *= l[i-1].V + (l[i].V-l[i-1].V)*(t-l[i-1].T)/(l[i].T-l[i-1].T)
		}
	}
	if s.under {
		g *= lowered(s.talks, s.c.At+d)
	}
	return g
}

// loudAs is a sound that comes out as loud as its shape says.
type loudAs struct {
	r    io.Reader
	hz   int
	s    *reelShape
	n    int // frames that went by
	a, b float64
}

func (x *loudAs) Read(p []byte) (int, error) {
	step := float64(x.hz) / float64(reelGrid)
	n, err := io.ReadFull(x.r, p[:len(p)&^7])
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	n &^= 7
	for i := 0; i < n; i += 8 {
		k := int(float64(x.n) / step)
		if x.n == 0 {
			x.a, x.b = x.s.at(0), x.s.at(1.0/reelGrid)
		} else if k != int(float64(x.n-1)/step) {
			x.a, x.b = x.b, x.s.at(float64(k+1)/reelGrid)
		}
		g := float32(x.a + (x.b-x.a)*(float64(x.n)/step-float64(k)))
		for _, j := range [2]int{i, i + 4} {
			binary.LittleEndian.PutUint32(p[j:], math.Float32bits(g*math.Float32frombits(binary.LittleEndian.Uint32(p[j:]))))
		}
		x.n++
	}
	return n, err
}

// ReelLength is where the last sound ends. Tracks that are off do not count.
func ReelLength(r *model.Reel) (end float64) {
	for _, t := range r.Tracks {
		for _, c := range t.Clips {
			if !t.Mute {
				end = max(end, c.At+c.Length)
			}
		}
	}
	return
}

// reelList is the piece as the mixer of the recorded shows wants it: see mixPieces.
func reelList(r *model.Reel, files map[string]string, more float64, hz int) []*showClip {
	talks := reelTalks(r)
	f := func(s float64) int64 { return int64(math.Round(s * float64(hz))) }
	var l []*showClip
	for i := range r.Tracks {
		t := &r.Tracks[i]
		for j := range t.Clips {
			c := &t.Clips[j]
			if t.Mute || f(c.Length) == 0 {
				continue
			}
			x := &showClip{at: f(c.At), end: f(c.At + c.Length), talk: true} // it carries its own volume
			x.open = func(ctx context.Context) (io.Reader, func(), error) {
				in, done, err := audio.Part(ctx, files[c.Key], c.From, c.Length, hz)
				if err != nil {
					return nil, nil, err
				}
				return &loudAs{r: in, hz: hz, s: shapeOf(t, c, talks, more)}, done, nil
			}
			l = append(l, x)
		}
	}
	return l
}

// ---------------------------------------------------------------- the finished piece

var makingReel sync.Mutex

// makeReels does those that wait, and those that a restart interrupted, one at a time.
func (a *App) makeReels() {
	makingReel.Lock()
	defer makingReel.Unlock()
	for a.ctx.Err() == nil {
		var r model.Reel
		if a.DB.Where("state IN ('waiting', 'making')").Order("updated_at, id").Limit(1).Find(&r).RowsAffected == 0 {
			return
		}
		err := a.makeReel(&r)
		if a.ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("a piece of the editing desk could not be made", "reel", r.ID, "error", err)
			a.DB.Model(&r).Updates(map[string]any{"state": "failed", "error": i18n.Pack(err)})
		}
		a.Bus.Publish(r.StationID, "reels", map[string]uint{"id": r.ID}, false)
	}
}

// MakeReel asks for it. Where it goes is already written in it.
func (a *App) MakeReel(r *model.Reel) error {
	if err := checkReel(r); err != nil {
		return err
	}
	r.State, r.Progress, r.Error, r.Changed = "waiting", 0, "", false
	err := a.DB.Model(r).Select("State", "Progress", "Error", "Changed", "Goal", "PodcastID", "EpisodeID").Updates(r).Error
	go a.makeReels()
	return err
}

func checkReel(r *model.Reel) error {
	type edge struct {
		t float64
		n int
	}
	var l []edge
	for _, t := range r.Tracks {
		for _, c := range t.Clips {
			if !t.Mute {
				l = append(l, edge{c.At, 1}, edge{c.At + c.Length, -1})
			}
		}
	}
	if len(l) == 0 {
		return i18n.Err("put_a_sound_on_the_desk_first")
	}
	slices.SortFunc(l, func(x, y edge) int { return cmp.Or(cmp.Compare(x.t, y.t), cmp.Compare(x.n, y.n)) })
	on := 0
	for _, x := range l {
		if on += x.n; on > reelAtOnce {
			return i18n.Err("n_sounds_together_at_most", "n", reelAtOnce)
		}
	}
	if ReelLength(r) > ReelLong {
		return i18n.Err("a_piece_lasts_n_hours_at_most", "n", int(ReelLong/3600))
	}
	return nil
}

func (a *App) makeReel(r *model.Reel) error {
	if err := checkReel(r); err != nil {
		return err
	}
	a.DB.Model(r).Update("state", "making")
	ctx, cancel := context.WithTimeout(audio.Behind(a.ctx), 2*time.Hour)
	defer cancel()
	e := a.Engine(r.StationID)
	st := e.Station()
	files := map[string]string{}
	for _, t := range r.Tracks {
		for i := range t.Clips {
			if c := &t.Clips[i]; !t.Mute {
				file, _, err := a.reelSource(&st, r.ID, c)
				if err != nil {
					return i18n.Err("title_is_not_there_anymore_take_it_off", "title", c.Title)
				}
				files[c.Key] = file
			}
		}
	}
	told := func(from, part int) func(done, of int64) {
		return func(done, of int64) {
			if n := from + int(done*int64(part)/of); n >= r.Progress+3 {
				r.Progress = n
				a.DB.Model(r).Update("progress", n)
				a.Bus.Publish(r.StationID, "reels", map[string]uint{"id": r.ID}, false)
			}
		}
	}
	// Twice: how loud it is can only be known at the end.
	hz := int(e.hz())
	loud, err := audio.LoudnessOf(ctx, hz, func(w io.Writer) error {
		b := bufio.NewWriterSize(w, 1<<18)
		return errors.Join(mixPieces(ctx, b, reelList(r, files, 0, hz), hz, told(0, 45)), b.Flush())
	})
	if err != nil {
		return err
	}
	if loud < -65 {
		return i18n.Err("nothing_is_heard_in_this_piece")
	}
	tmp := a.Path("tmp", "reel-"+Token(8)+".mp3")
	defer os.Remove(tmp)
	if err := a.encodeShow(ctx, tmp, reelList(r, files, max(-30, min(showTarget(st.Broadcast)-loud, 30)), hz), hz, told(45, 50)); err != nil {
		return err
	}
	var now model.Reel // somebody may have gone on with it, or deleted it, in the meantime
	if a.DB.First(&now, r.ID).Error != nil {
		return nil
	}
	now.Goal, now.PodcastID, now.EpisodeID = r.Goal, r.PodcastID, r.EpisodeID
	now.Length = ReelLength(r)
	if r.Goal == "episode" {
		err = a.reelEpisode(&now, tmp)
	} else {
		err = a.reelMedia(&now, &st, tmp)
	}
	if err != nil {
		return err
	}
	now.State, now.Error, now.Progress = "ready", "", 100
	if err := a.DB.Model(&now).Select("State", "Error", "Progress", "Length", "MediaID", "PodcastID", "EpisodeID").Updates(&now).Error; err != nil {
		return err
	}
	e.logf("The piece %q of the editing desk is ready: %s", now.Title, time.Duration(now.Length*float64(time.Second)).Round(time.Second))
	return nil
}

// reelMedia puts the piece with the music, in the place of the one before.
func (a *App) reelMedia(r *model.Reel, st *model.Station, tmp string) error {
	d, err := a.Driver(st.MediaStorageID)
	if err != nil {
		return err
	}
	var old model.Media
	dst := ""
	if r.MediaID != nil && a.DB.Where("storage_id = ?", st.MediaStorageID).First(&old, *r.MediaID).Error == nil {
		dst = old.Path
	} else if dst, err = FreeName(d, path.Join(ReelDir, SafeName(r.Title)+".mp3")); err != nil {
		return err
	}
	m, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
	if err != nil {
		return err
	}
	zero := 0.0
	m.CueIn, m.CueOut = &zero, &m.Length // its silences are wanted
	set := []string{"CueIn", "CueOut"}
	if old.ID == 0 { // somebody may have corrected them since
		m.Title, m.Artist, m.Artists = r.Title, st.Name, []string{st.Name}
		m.SongID = SongID(m.Artist, m.Title)
		set = append(set, "Title", "Artist", "Artists", "SongID")
	}
	r.MediaID = &m.ID
	return a.DB.Model(m).Select(set).Updates(m).Error
}

// reelEpisode puts it in an episode: a new one is a draft, until somebody publishes it.
func (a *App) reelEpisode(r *model.Reel, tmp string) error {
	var p model.Podcast
	if r.PodcastID == nil || a.DB.Where("station_id = ? AND source = 'manual'", r.StationID).First(&p, *r.PodcastID).Error != nil {
		return i18n.Err("the_podcast_is_not_there_anymore")
	}
	fi, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	var l model.StorageLocation
	a.CountPodcasts(p.StorageID)
	if a.DB.First(&l, p.StorageID).Error == nil && l.QuotaBytes > 0 && l.UsedBytes+fi.Size() > l.QuotaBytes {
		return i18n.Err("no_space_left_the_podcast_storage")
	}
	d, err := a.Driver(p.StorageID)
	if err != nil {
		return err
	}
	var e model.Episode
	born := r.EpisodeID == nil || a.DB.Where("podcast_id = ?", p.ID).First(&e, *r.EpisodeID).Error != nil
	if born {
		e = model.Episode{PodcastID: p.ID, GUID: Token(12), Title: r.Title, PublishAt: Ptr(time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)), CreatedAt: time.Now()} // that is how a draft is written
		if err := a.DB.Create(&e).Error; err != nil {
			return err
		}
	}
	dst := storage.Clean("podcast-" + utoa(p.ID) + "/" + utoa(e.ID) + "-" + strconv.FormatInt(time.Now().Unix(), 36) + ".mp3")
	if err := d.Put(dst, tmp); err != nil {
		if born {
			a.DB.Delete(&e)
		}
		return err
	}
	old := e.MediaPath
	if e.MediaID != nil {
		old = "" // it was in the library, and stays there
	}
	name := SafeName(e.Title) + ".mp3"
	e.MediaPath, e.MediaName, e.Mime, e.Size, e.Length, e.MediaID, e.RecordingID, e.Cuts, e.Chapters = dst, name, audio.Mime(name), fi.Size(), r.Length, nil, nil, nil, nil
	if err := a.SaveSound(&p, &e); err != nil {
		return err
	}
	if old != "" && old != dst {
		_ = a.Discard(p.StorageID, d, old)
	}
	r.EpisodeID = &e.ID
	return nil
}

// DropReel deletes a piece of work. What came out of it stays where it is.
func (a *App) DropReel(r *model.Reel) error {
	if err := a.DB.Delete(r).Error; err != nil {
		return err
	}
	a.discardLocal(a.reelDir(r.ID))
	return nil
}

// CopyReel begins another one from it, with its sounds.
func (a *App) CopyReel(r *model.Reel, title, by string) (*model.Reel, error) {
	n := &model.Reel{StationID: r.StationID, By: by, Title: title, Tracks: r.Tracks, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := a.DB.Create(n).Error; err != nil {
		return nil, err
	}
	files, _ := os.ReadDir(a.reelDir(r.ID))
	for _, f := range files {
		if !r.Uses(strings.TrimSuffix(f.Name(), ".flac")) {
			continue
		}
		if err := errors.Join(os.MkdirAll(a.reelDir(n.ID), 0o755), twinFile(filepath.Join(a.reelDir(r.ID), f.Name()), filepath.Join(a.reelDir(n.ID), f.Name()))); err != nil {
			_ = a.DropReel(n)
			return nil, err
		}
	}
	return n, nil
}

// twinFile is a second name for a file that never changes, or a copy of it where the disk cannot do that.
func twinFile(from, to string) error {
	if os.Link(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// tendReels deletes the sounds that nobody uses any more, once nobody can ask for them back, and the drawings nobody looks at.
func (a *App) tendReels() {
	dirs, _ := os.ReadDir(a.Path("reels"))
	for _, d := range dirs {
		var r model.Reel
		id, _ := strconv.ParseUint(d.Name(), 10, 0)
		if a.DB.Limit(1).Find(&r, id).Error != nil {
			return
		}
		files, _ := os.ReadDir(a.Path("reels", d.Name()))
		for _, f := range files {
			if fi, err := f.Info(); err == nil && time.Since(fi.ModTime()) > changesDays*24*time.Hour && !r.Uses(strings.TrimSuffix(f.Name(), ".flac")) {
				_ = os.Remove(a.Path("reels", d.Name(), f.Name()))
			}
		}
		_ = os.Remove(a.Path("reels", d.Name())) // only if it is empty
	}
	looks, _ := os.ReadDir(a.Path("cache", "looks"))
	for _, f := range looks {
		if fi, err := f.Info(); err == nil && time.Since(fi.ModTime()) > 30*24*time.Hour {
			_ = os.Remove(a.Path("cache", "looks", f.Name()))
		}
	}
}
