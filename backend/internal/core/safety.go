package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/safety"
	"openregia/internal/video"
)

// A live show can go out a few seconds late: see internal/safety. A key throws away what has not gone out yet, and a jingle, or the
// music, takes its place. Everything that leaves the station is made after that point, so what was thrown away is nowhere: not in
// the streams, not in the calls, not in the video, not in the recordings.

const (
	leastSafety = 5
	MostSafety  = 20
	longCover   = 20              // seconds of a jingle
	farAway     = 2 * time.Second // between what a DJ says in another program and its arrival here
)

// Lateness is how many seconds late a show goes out: as the station wants, or more if the host asks for more. 0: at once.
func Lateness(st *model.Station, asked float64) float64 {
	v := max(st.Broadcast.SafetySeconds, asked)
	if !(v > 0) {
		return 0
	}
	return min(max(v, leastSafety), MostSafety)
}

// cushion is what a show that goes out late needs to know of itself.
type cushion struct {
	*safety.Delay
	line *Line // the browser sends it in numbered pieces

	mu     sync.Mutex
	asked  string // the last title, which may not be true on air yet
	cover  []int16
	titled string // what the cover is, when it is a track
	hang   func() // leaves who is sending
	poured chan struct{}
	relief *Relief // it is the show of who takes the place of somebody
}

// long tells whether there is time to throw something away. Who takes the place of somebody has a moment in hand in any case.
func (d *cushion) long() bool { return d != nil && d.State().Want >= leastSafety }

// Safety tells the host how many seconds can still be thrown away. nil: the show goes out at once.
func (l *Live) Safety() *safety.State {
	if l == nil || !l.late.long() {
		return nil
	}
	s := l.late.State()
	if x := l.late.line; x != nil {
		x.mu.Lock()
		s.Deaf = s.Deaf || x.deafTo > 0
		x.mu.Unlock()
	}
	return &s
}

// goLate is goLive for a show that goes out some seconds after it is made.
func (e *Engine) goLate(seconds float64, s *model.Streamer, in []string, client, after string, r io.Reader, closeFn func(), ready func(*Live) error) error {
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		l := e.Live()
		if l == nil || l.StreamerID != s.ID || l.late == nil || l.late.line != nil {
			break
		}
		if l.late.Again() { // the line dropped, and the last words have not gone out yet: nobody hears that anything happened
			return e.joins(l, in, r, closeFn, ready)
		}
	}
	return e.airsLate(&cushion{Delay: safety.New(seconds, e.hz().Num(), e.filmMoves), hang: closeFn, poured: make(chan struct{})}, in, s, client, after, r, ready)
}

// airsLate puts on air what comes out of the delay.
func (e *Engine) airsLate(d *cushion, in []string, s *model.Streamer, client, after string, r io.Reader, ready func(*Live) error) error {
	ctx, cancel := context.WithCancel(e.app.ctx)
	defer cancel()
	defer d.Close()
	cmd := exec.CommandContext(ctx, "ffmpeg", lateEncoder(e.hz().String())...)
	cmd.Stdin = d
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	go e.pour(ctx, in, r, d)
	if err := cmd.Start(); err != nil {
		return err
	}
	if d.relief != nil && !d.relief.waits() {
		cancel()
		_ = cmd.Wait()
		return nil
	}
	stop := func() {
		d.Close()
		d.mu.Lock()
		hang := d.hang
		d.mu.Unlock()
		hang()
	}
	err = e.goLive(nil, d, s, "audio/mpeg", client, after, out, stop, ready)
	stop()
	cancel()
	_ = cmd.Wait()
	return err
}

func lateEncoder(rate string) []string {
	// Nothing has to be guessed about this sound: looking into it first would keep more than a second of it.
	return []string{"-hide_banner", "-loglevel", "error", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", rate, "-ac", "2", "-i", "pipe:0", "-c:a", "libmp3lame", "-b:a", "320k", "-flush_packets", "1", "-id3v2_version", "0", "-f", "mp3", "pipe:1"}
}

// joins puts a new connection in the place of the one that dropped.
func (e *Engine) joins(l *Live, in []string, r io.Reader, closeFn func(), ready func(*Live) error) error {
	l.late.mu.Lock()
	l.late.hang, l.late.poured = closeFn, make(chan struct{})
	l.late.mu.Unlock()
	if ready != nil {
		if err := ready(l); err != nil {
			l.late.End()
			return err
		}
	}
	e.logf("Live: %s is back", l.Name)
	e.pour(e.app.ctx, in, r, l.late)
	return nil
}

// pour decodes what arrives, until it ends.
func (e *Engine) pour(ctx context.Context, in []string, r io.Reader, d *cushion) {
	d.mu.Lock()
	done := d.poured
	d.mu.Unlock()
	defer close(done)
	defer d.End()
	cmd := exec.CommandContext(ctx, "ffmpeg", slices.Concat([]string{"-hide_banner", "-loglevel", "error", "-fflags", "+nobuffer", "-probesize", "4096", "-analyzeduration", "0"}, in,
		[]string{"-vn", "-ac", "2", "-ar", strconv.Itoa(d.Rate()), "-f", "s16le", "-flush_packets", "1", "pipe:1"})...)
	cmd.Stdin, cmd.Stdout = r, d
	cmd.WaitDelay = 5 * time.Second // who sends may hold the connection open after the sound cannot be read any more
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		slog.Warn("the sound of a live show ended with an error", "station", e.id, "err", err)
	}
}

// lateInput tells ffmpeg what a program sends. It is never asked to guess: see audio.Pipe.
func lateInput(ctype string) []string {
	f := liveExt(ctype)
	if f == "mka" {
		f = "matroska"
	}
	return []string{"-f", f, "-i", "pipe:0"}
}

// leaving tells whether a show has ended, and only its last words have still to go out.
func (l *Live) leaving() bool { return l.late != nil && l.late.Over() }

// ---------------------------------------------------------------- the key

// Rescue throws away everything that the listeners have not heard yet. upto is the last piece that the browser had recorded when
// the key was pressed, 0 if it is not known. It tells how many seconds are gone.
func (e *Engine) Rescue(upto int64) (float64, error) {
	l := e.Live()
	if l == nil {
		return 0, i18n.Err("no_dj_is_live")
	}
	if !l.late.long() {
		return 0, i18n.Err("this_show_goes_out_at_once")
	}
	d := l.late
	d.mu.Lock()
	cover, titled := d.cover, d.titled
	d.mu.Unlock()
	var gone float64
	said := time.Now()
	if d.line != nil {
		gone = d.line.rescue(d.Delay, cover, upto)
	} else {
		gone = d.Drop(cover, farAway)
	}
	if s := e.seen.Load(); s != nil {
		s.drop()
	}
	if titled != "" {
		e.liveTitle(l, titled)
	}
	d.mu.Lock()
	asked := d.asked
	d.mu.Unlock()
	d.At(safety.Last, func() { e.liveTitle(l, asked) })
	if titled != "" {
		go e.safely(func() { e.prepareCover(l) }) // another track, the next time
	}
	e.forget(l, said.Add(-time.Duration((gone+1.5)*float64(time.Second))), said.Add(farAway+time.Second))
	e.logf("Live: %.1f seconds of %s were thrown away before anybody heard them", gone, l.Name)
	e.app.Bus.Publish(e.id, "live", nil, false)
	return gone, nil
}

// prepareCover has ready what takes the place of the sound that is thrown away: when the key is pressed there is no time.
func (e *Engine) prepareCover(l *Live) {
	st := e.Station()
	var m model.Media
	long, titled := float64(longCover), ""
	if id := st.Broadcast.SafetyJingle; id == 0 || e.app.DB.Where("storage_id = ? AND length > 0", st.MediaStorageID).First(&m, id).Error != nil {
		long = l.late.State().Want + farAway.Seconds() // all the seconds are back when it ends
		if m = e.coverTrack(long); m.ID == 0 {
			return // silence, then
		}
		titled = songText(m.Artist, m.Title)
	}
	d, err := e.app.Driver(m.StorageID)
	if err != nil {
		return
	}
	file, err := fetch(d, m.Path, time.Minute)
	if err != nil {
		slog.Warn("what covers a show is not ready", "station", e.id, "err", err)
		return
	}
	in, out := cues(&m, st.Broadcast)
	g, _ := gain(&m, st.Broadcast)
	long = min(long, out-in)
	pcm, err := pieceOf(e.app.ctx, file, l.late.Rate(), in, long, g, titled != "" || long == longCover)
	if err != nil {
		slog.Warn("what covers a show is not ready", "station", e.id, "err", err)
		return
	}
	l.late.mu.Lock()
	l.late.cover, l.late.titled = pcm, titled
	l.late.mu.Unlock()
}

// coverTrack draws a track of those on air now, not heard for a while. Where a special period has none, the usual ones are better
// than silence.
func (e *Engine) coverTrack(long float64) (m model.Media) {
	st := e.st.Load()
	for _, on := range []string{"coalesce(p.season_on, p.is_enabled)", "p.is_enabled"} {
		e.app.DB.Raw(`SELECT m.* FROM media m WHERE m.storage_id = ? AND m.length > ? AND EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
			WHERE pm.media_id = m.id AND p.station_id = ? AND `+on+` AND NOT p.is_jingle AND p.source = 'songs')
			ORDER BY EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = m.id AND h.station_id = ? AND h.started_at > ?), random() LIMIT 1`, st.MediaStorageID, long, st.ID, st.ID, time.Now().Add(-3*time.Hour)).Scan(&m)
		if m.ID > 0 {
			break
		}
	}
	return m
}

// pieceOf decodes some seconds of a track, at a volume. fades: it does not end by itself.
func pieceOf(ctx context.Context, file string, rate int, from, long, db float64, fades bool) ([]int16, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	how := fmt.Sprintf("volume=%.2fdB,alimiter=limit=0.89:level=false", db)
	if fades {
		how += fmt.Sprintf(",afade=t=in:d=0.2,afade=t=out:st=%.2f:d=0.8", max(0, long-0.8))
	}
	b, err := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-ss", fmt.Sprintf("%.3f", from), "-t", fmt.Sprintf("%.3f", long)}, audio.In(file), []string{"-vn", "-af", how, "-ar", strconv.Itoa(rate), "-ac", "2", "-f", "s16le", "-"})...).Output()
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, errors.New("no sound")
	}
	pcm := make([]int16, len(b)/4*2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return pcm, nil
}

// ---------------------------------------------------------------- the camera

// Seen is where the pictures of the host arrive. They wait as long as the sound that goes with them, and share its fate. Where a
// show goes out at once they do not stop here.
type Seen struct {
	e     *Engine
	cam   *video.Camera
	again func() // asks for a recording that begins now
	mu    sync.Mutex
	lost  bool // what comes belongs to a recording that lost a piece
	hid   bool
	last  video.Turn
}

// See wants what begins the recording again after something was thrown away: the recordings cannot be read from the middle.
func (e *Engine) See(cam *video.Camera, again func()) *Seen {
	s := &Seen{e: e, cam: cam, again: again}
	e.seen.Store(s)
	return s
}

func (s *Seen) at(kind int, do func()) {
	if l := s.e.Live(); l != nil && l.late != nil {
		l.late.At(kind, do)
	} else if kind == safety.Still {
		go do()
	} else {
		do()
	}
}

func (s *Seen) Write(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.lost {
		s.at(safety.Gone, func() { s.cam.Write(b) })
	}
}

func (s *Seen) Start(at float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lost = false
	s.at(safety.Gone, func() { s.cam.Start(at) })
	if t := s.last; s.hid {
		t.At = at
		s.at(safety.Gone, func() {
			s.cam.Show(t)
			s.mu.Lock()
			s.hid = false
			s.mu.Unlock()
		})
	}
}

func (s *Seen) Show(t video.Turn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last = t; !s.lost {
		s.at(safety.Gone, func() { s.cam.Show(t) })
	}
}

// End says that nothing else will be filmed.
func (s *Seen) End() {
	s.at(safety.Still, func() {
		go s.e.safely(func() {
			s.e.FilmEnds(s.cam)
			s.e.seen.CompareAndSwap(s, nil)
		})
	})
}

func (s *Seen) drop() {
	s.mu.Lock()
	s.lost, s.hid = true, true
	s.mu.Unlock()
	s.cam.Hide()
	if s.again != nil {
		go s.again()
	}
}

// filmMoves keeps the lips with the voice while the delay changes.
func (e *Engine) filmMoves(sec float64) {
	if s := e.seen.Load(); s != nil {
		s.cam.Shift(sec)
	}
}

// ---------------------------------------------------------------- the voices on their own

const silenced = "silenced.txt" // next to the voices, whose names have a space: see rtc.Found

// forget remembers which moments must not be heard in the voices that are recorded one by one.
func (e *Engine) forget(l *Live, from, to time.Time) {
	dirs, _ := filepath.Glob(e.app.Path("tmp", "voices-"+utoa(l.SessionID)+"-*"))
	for _, d := range dirs {
		f, err := os.OpenFile(filepath.Join(d, silenced), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			slog.Error("the voices of the show keep what was thrown away", "station", e.id, "err", err)
			continue
		}
		fmt.Fprintf(f, "%.3f %.3f\n", max(0, from.Sub(l.Started).Seconds()), to.Sub(l.Started).Seconds())
		f.Close()
	}
}

// hush takes those moments out of a voice.
func hush(ctx context.Context, file, moments string) error {
	var when []string
	for _, l := range strings.Split(strings.TrimSpace(moments), "\n") {
		var a, b float64
		if n, _ := fmt.Sscan(l, &a, &b); n == 2 {
			when = append(when, "between(t,"+strconv.FormatFloat(a, 'f', 3, 64)+","+strconv.FormatFloat(b, 'f', 3, 64)+")")
		}
	}
	if len(when) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	codec := []string{"-c:a", "libopus", "-b:a", "96k"}
	if filepath.Ext(file) == ".wav" {
		codec = []string{"-c:a", "pcm_s16le"}
	}
	to := filepath.Join(filepath.Dir(file), "hushed"+filepath.Ext(file)) // no space in its name: see rtc.Found
	if out, err := audio.Command(audio.Behind(ctx), "ffmpeg", slices.Concat([]string{"-v", "error", "-y"}, audio.In(file), []string{"-af", "volume=0:enable='" + strings.Join(when, "+") + "'"}, codec, []string{to})...).CombinedOutput(); err != nil {
		os.Remove(to)
		return fmt.Errorf("%w: %s", err, out)
	}
	return os.Rename(to, file)
}
