package core

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/level"
	"openregia/internal/liq"
	"openregia/internal/model"
)

// A sound is set by ear while some music plays, and only who sets it hears it: the music goes through the same pieces as the station,
// in a Liquidsoap of its own, twice at the same moment. One is how it sounds now, the other how it would.

// EarTrial is what one wants to hear.
type EarTrial struct {
	Target string    `json:"target"` // liq.EarStation, liq.OwnHLS or the number of an address
	Sound  string    `json:"sound"`  // as in model.Mount
	Ear    model.Ear `json:"ear"`
	Media  uint      `json:"media"` // a track to begin with. 0: the one on air
}

func (t *EarTrial) own() *liq.Own {
	o := &liq.Own{Plain: t.Sound == "plain", Ear: t.Ear}
	if t.Sound == "ear" {
		o.ID = t.Target
	}
	return o
}

// Tryout is somebody who listens.
type Tryout struct {
	e       *Engine
	dir     string
	set     model.BroadcastConfig
	before  *liq.Own
	pipes   [2]*os.File
	stop    context.CancelFunc
	done    chan struct{}
	levels  [2]*level.Meter
	mu      sync.Mutex
	names   map[uint]*model.Media
	playing *model.Media
}

const (
	tryoutsMost = 3 // at the same time, on a server
	tryoutLong  = 30 * time.Minute
	tryoutPiece = 3528 // samples that travel together: 80 ms, or a little less
)

type tryouts struct {
	mu  sync.Mutex
	all map[uint]*Tryout // by user: one each
}

// Try begins. It ends with the context, or with Close.
func (e *Engine) Try(ctx context.Context, user uint, t EarTrial) (*Tryout, error) {
	st := e.Current()
	x := &Tryout{e: e, set: st.Broadcast, done: make(chan struct{}), names: map[uint]*model.Media{}, before: &liq.Own{}}
	known := t.Target == liq.EarStation || t.Target == liq.OwnHLS
	for _, m := range e.Mounts() {
		known = known || mountID(&m) == t.Target
	}
	if !known {
		return nil, i18n.Err("item_not_found")
	}
	for _, o := range liq.Owns(st, e.Mounts()) {
		if o.ID == t.Target {
			x.before = &o
		}
	}
	ctx, x.stop = context.WithTimeout(audio.Behind(ctx), tryoutLong) // the radio comes first
	all := &e.app.tryouts
	all.mu.Lock()
	old := all.all[user]
	if old == nil && len(all.all) >= tryoutsMost {
		all.mu.Unlock()
		x.stop()
		return nil, i18n.Err("too_many_people_are_trying_a_sound")
	}
	if all.all == nil {
		all.all = map[uint]*Tryout{}
	}
	all.all[user] = x
	all.mu.Unlock()
	if old != nil {
		old.Close()
	}
	over := func() {
		x.stop()
		for _, f := range x.pipes {
			if f != nil {
				f.Close()
			}
		}
		if x.dir != "" {
			os.RemoveAll(x.dir)
		}
		close(x.done)
		all.mu.Lock()
		if all.all[user] == x {
			delete(all.all, user)
		}
		all.mu.Unlock()
	}
	if err := x.start(ctx, t, over); err != nil {
		over()
		return nil, err
	}
	return x, nil
}

func (x *Tryout) socket() string { return filepath.Join(x.dir, "ls.sock") }

func (x *Tryout) start(ctx context.Context, t EarTrial, over func()) (err error) {
	e := x.e
	var tracks []string
	for _, m := range e.tryTracks(t.Media) {
		if s, err := x.track(m); err == nil {
			tracks = append(tracks, s)
		}
	}
	if len(tracks) == 0 {
		return i18n.Err("there_is_no_track_to_try_a_sound_with")
	}
	if x.dir, err = os.MkdirTemp(e.app.Path("tmp"), "try"); err != nil {
		return err
	}
	var files [2]string
	for i := range files {
		files[i] = filepath.Join(x.dir, fmt.Sprintf("sound%d", i))
		if err = syscall.Mkfifo(files[i], 0o600); err != nil {
			return err
		}
		if x.pipes[i], err = os.OpenFile(files[i], os.O_RDWR|syscall.O_NONBLOCK, 0); err != nil { // for writing too: it does not wait for the other end
			return err
		}
		x.levels[i] = level.New(x.set.Hz())
	}
	script := filepath.Join(x.dir, "try.liq")
	if err = os.WriteFile(script, []byte(liq.Try(x.set, tracks, x.before, t.own(), x.socket(), files[0], files[1])), 0o600); err != nil {
		return err
	}
	cmd := audio.Command(ctx, "liquidsoap", script)
	cmd.Dir = x.dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	said, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	go func() {
		defer caught("tryout")
		defer over()
		last := ""
		for l := bufio.NewScanner(said); l.Scan(); {
			var id uint
			if n, _ := fmt.Sscanf(l.Text(), "BEGINS %d", &id); n == 1 {
				x.mu.Lock()
				x.playing = x.names[id]
				x.mu.Unlock()
			} else if l.Text() != "" {
				last = l.Text()
			}
		}
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			slog.Warn("trying a sound stopped by itself", "station", e.id, "err", err, "said", last)
		}
	}()
	return nil
}

// Close ends it, and waits until it is over.
func (x *Tryout) Close() {
	x.stop()
	<-x.done
}

// tryTracks are some tracks of the station: the one that somebody chose, or the one on air, and two more.
func (e *Engine) tryTracks(chosen uint) (out []*model.Media) {
	storage := e.Current().MediaStorageID
	one := func(id uint) {
		var m model.Media
		if e.app.DB.Where("storage_id = ?", storage).First(&m, id).Error == nil {
			out = append(out, &m)
		}
	}
	if chosen > 0 {
		one(chosen)
	} else if on := e.OnAirNow(); on != nil && on.MediaID != nil && !on.Jingle {
		one(*on.MediaID)
	}
	var more []*model.Media
	e.app.DB.Raw(`SELECT m.* FROM media m JOIN playlist_media pm ON pm.media_id = m.id JOIN playlists p ON p.id = pm.playlist_id
		WHERE p.station_id = ? AND p.is_enabled AND NOT p.is_jingle AND p.type = 'default' AND m.length > 30 ORDER BY random() LIMIT 2`, e.id).Scan(&more)
	if len(out)+len(more) == 0 {
		e.app.DB.Where("storage_id = ? AND length > 30", storage).Order("random()").Limit(2).Find(&more)
	}
	return append(out, more...)
}

// track is the address of one, as the station would play it. It begins where the music is in full swing.
func (x *Tryout) track(m *model.Media) (string, error) {
	d, err := x.e.app.Driver(m.StorageID)
	if err != nil {
		return "", err
	}
	file, err := fetch(d, m.Path, 20*time.Second)
	if err != nil {
		return "", err
	}
	x.mu.Lock()
	x.names[m.ID] = m
	x.mu.Unlock()
	in, out := cues(m, x.set)
	return x.e.goingOn(&model.QueueItem{ID: m.ID, Title: m.Title, Artist: m.Artist, Album: m.Album}, span{in: in, out: out, file: file, media: m}, in+(out-in)/3), nil
}

// Change sets what one hears after.
func (x *Tryout) Change(t EarTrial) error {
	o := t.own()
	var bad error
	if t.Sound == "ear" {
		bad = x.command(liq.EarCommand("after", t.Ear, &x.set))
	}
	return errors.Join(bad, x.command(liq.TryHow("after", o)))
}

// Play goes to another track. 0: any.
func (x *Tryout) Play(id uint) error {
	for _, m := range x.e.tryTracks(id) {
		x.mu.Lock()
		same := x.playing != nil && x.playing.ID == m.ID
		x.mu.Unlock()
		if id == 0 && same {
			continue
		}
		uri, err := x.track(m)
		if err != nil {
			continue
		}
		return x.command("openregia.play " + uri)
	}
	return x.command("openregia.play")
}

func (x *Tryout) command(c string) error {
	for end := time.Now().Add(8 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		s, err := liq.Command(x.socket(), c)
		if err == nil && !strings.Contains(s, "OK") {
			return fmt.Errorf("the sound cannot change: %s", s)
		}
		if err == nil || time.Now().After(end) {
			return err
		}
		select {
		case <-x.done: // it is over
			return err
		default: // it is starting
		}
	}
}

// TryState is what one sees while listening.
type TryState struct {
	Before float64 `json:"before"` // LUFS, in the last three seconds
	After  float64 `json:"after"`
	Cut    int64   `json:"cut"` // samples of the second one at full scale
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Media  uint    `json:"media"`
}

func (x *Tryout) State() TryState {
	x.mu.Lock()
	m := x.playing
	x.mu.Unlock()
	b, _, _ := x.levels[0].Read()
	a, _, _ := x.levels[1].Read()
	s := TryState{Before: b.Loudness, After: a.Loudness, Cut: a.Full}
	if m != nil {
		s.Title, s.Artist, s.Media = cmp.Or(m.Title, filepath.Base(m.Path)), m.Artist, m.ID
	}
	return s
}

// Next waits for a piece of both sounds: for each sample the two sides of the first, then those of the second.
func (x *Tryout) Next() ([]byte, error) {
	var two [2][]byte
	for i, f := range x.pipes {
		two[i] = make([]byte, tryoutPiece*4)
		_ = f.SetReadDeadline(time.Now().Add(15 * time.Second))
		if _, err := io.ReadFull(f, two[i]); err != nil {
			return nil, err
		}
		x.levels[i].Add(two[i])
	}
	out := make([]byte, 0, tryoutPiece*8)
	for k := 0; k < tryoutPiece*4; k += 4 {
		out = append(append(out, two[0][k:k+4]...), two[1][k:k+4]...)
	}
	return out, nil
}
