package core

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// The test channel: an address that nobody can guess, where who manages a station hears a playlist, another time of the schedule or
// another sound, as it would be on air, while the station goes on. It has a Liquidsoap of its own only while somebody listens.

// ChannelWish is what one wants to hear there.
type ChannelWish struct {
	Kind     string     `json:"kind"`     // playlist, time
	Playlist uint       `json:"playlist"` // for the first
	At       time.Time  `json:"at"`       // for the second
	Sound    string     `json:"sound"`    // empty: that of the station. Otherwise as in BroadcastConfig.Processing
	Ear      *model.Ear `json:"ear"`      // one that nobody has saved yet. nil: the one of the station
	Hours    int        `json:"hours"`    // how long the address works
}

const (
	ChannelHours  = 24 // at most
	channelTracks = 200
	channelLong   = 3 * time.Hour // of the schedule
	channelEars   = 5             // people on the same one
	channelsMost  = 3             // playing at the same time, on a server
	channelRest   = 30 * time.Second
	channelKbps   = 192
)

type channelTrack struct {
	m      *model.Media
	title  string
	artist string
	jingle bool
	mix    bool
	skip   float64 // of the first one, when it had already begun
}

// Channel is an open one.
type Channel struct {
	Code  string      `json:"-"`
	Wish  ChannelWish `json:"wish"`
	Until time.Time   `json:"until"`
	What  string      `json:"what"` // the name of the playlist

	e      *Engine
	set    model.BroadcastConfig
	tracks []channelTrack
	over   chan struct{}

	mu     sync.Mutex
	shut   bool
	ears   map[chan []byte]struct{}
	recent [][]byte // the last seconds, for who comes in
	stop   context.CancelFunc
	dir    string
	on     int // the track that plays. Below zero: none
	moved  chan struct{}
	rest   *time.Timer
}

// OpenChannel makes an address. The one of before stops working.
func (e *Engine) OpenChannel(ctx context.Context, w ChannelWish) (*Channel, error) {
	c := &Channel{Code: Token(24), Wish: w, e: e, set: e.Current().Broadcast, over: make(chan struct{}), ears: map[chan []byte]struct{}{}, on: -1}
	switch w.Sound {
	case "":
	case "ear":
		if w.Ear != nil {
			c.set.Ear = *w.Ear
		}
		c.set.Ear.Kept()
		c.set.Processing = w.Sound
	case "none", "soft", "radio", "voice":
		c.set.Processing = w.Sound
	default:
		return nil, i18n.Err("invalid_audio_setting")
	}
	if w.Hours < 1 || w.Hours > ChannelHours {
		return nil, i18n.Err("keep_it_open_for_one_to_hours", "hours", ChannelHours)
	}
	var err error
	switch w.Kind {
	case "playlist":
		err = c.ofPlaylist(w.Playlist)
	case "time":
		err = c.ofTime(ctx, w.At)
	default:
		err = i18n.Err("invalid_data")
	}
	if err != nil {
		return nil, err
	}
	if len(c.tracks) == 0 {
		return nil, i18n.Err("there_is_nothing_to_hear_there")
	}
	c.Until = time.Now().Add(time.Duration(w.Hours) * time.Hour)
	if old := e.channel.Swap(c); old != nil {
		old.Close()
	}
	time.AfterFunc(time.Until(c.Until), c.Close)
	return c, nil
}

// Channel is the one of a station that works now, or nil.
func (e *Engine) Channel() *Channel {
	if c := e.channel.Load(); c != nil && time.Now().Before(c.Until) {
		return c
	}
	return nil
}

func (c *Channel) ofPlaylist(id uint) error {
	pl, tracks, err := c.playlist(id)
	if err != nil {
		return err
	}
	c.What, c.tracks = pl.Name, tracks
	if pl.Source != model.SourceGroup {
		return nil
	}
	lists, at := make([][]channelTrack, len(pl.Members)), make([]int, len(pl.Members))
	for i, g := range pl.Members {
		if _, lists[i], err = c.playlist(g.PlaylistID); err != nil {
			return err
		}
	}
	for turn := 0; turn < channelTracks && len(c.tracks) < channelTracks; turn++ {
		for i, g := range pl.Members {
			for range max(g.Count, 1) {
				if l := lists[i]; len(l) > 0 {
					c.tracks = append(c.tracks, l[at[i]%len(l)])
					at[i]++
				}
			}
		}
	}
	return nil
}

// playlist finds its tracks, in their order.
func (c *Channel) playlist(id uint) (pl model.Playlist, tracks []channelTrack, err error) {
	db := c.e.app.DB
	if db.Where("station_id = ?", c.e.id).Limit(1).Find(&pl, id).RowsAffected == 0 {
		return pl, nil, i18n.Err("item_not_found")
	}
	if pl.Source == model.SourceRemote {
		return pl, nil, i18n.Err("a_stream_from_outside_cannot_be_tried")
	}
	order := "pm.shuffle_pos, pm.id"
	if pl.Order == model.OrderSequential {
		order = "pm.position, pm.id"
	} else if pl.Order == model.OrderRandom {
		order = "random()"
	}
	var ms []*model.Media
	if err := db.Raw(`SELECT m.* FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = ? AND m.length > 0 ORDER BY `+order+` LIMIT ?`, pl.ID, channelTracks).Scan(&ms).Error; err != nil {
		return pl, nil, err
	}
	for _, m := range ms {
		tracks = append(tracks, channelTrack{m: m, title: m.Title, artist: m.Artist, jingle: pl.IsJingle, mix: pl.Mix})
	}
	return pl, tracks, nil
}

func (c *Channel) ofTime(ctx context.Context, at time.Time) error {
	r, err := c.e.Rehearse(ctx, at, at.Add(channelLong))
	if err != nil {
		return err
	}
	ids := []uint{0}
	for _, x := range r.Items {
		ids = append(ids, x.MediaID)
	}
	var ms []*model.Media
	if err := c.e.app.DB.Where("storage_id = ? AND id IN ?", c.e.Current().MediaStorageID, ids).Find(&ms).Error; err != nil {
		return err
	}
	for i, x := range r.Items {
		k := slices.IndexFunc(ms, func(m *model.Media) bool { return m.ID == x.MediaID })
		if k < 0 || len(c.tracks) == channelTracks { // who talks live, or a stream from outside
			continue
		}
		t := channelTrack{m: ms[k], title: x.Title, artist: x.Artist, jingle: x.Kind != "track", mix: x.list != nil && x.list.Mix}
		if i == 0 {
			t.skip = max(at.Sub(x.At).Seconds(), 0)
		}
		c.tracks = append(c.tracks, t)
	}
	return nil
}

// Close ends it for good.
func (c *Channel) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shut {
		return
	}
	c.shut = true
	close(c.over)
	c.quiet()
	c.e.channel.CompareAndSwap(c, nil)
}

// quiet ends its Liquidsoap. With mu held.
func (c *Channel) quiet() {
	if c.stop != nil {
		c.stop()
		c.stop, c.recent, c.on = nil, nil, -1
	}
}

// ---------------------------------------------------------------- who listens

// Serve is an HTTP answer that lasts as long as one listens.
func (c *Channel) Serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "audio/mpeg")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodHead {
		return
	}
	ear, first, err := c.enter()
	if err != nil {
		h.Del("Content-Type")
		http.Error(w, i18n.Error(i18n.Lang(r), err), http.StatusServiceUnavailable)
		return
	}
	defer c.leave(ear)
	rc := http.NewResponseController(w)
	send := func(b []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(20 * time.Second))
		_, err := w.Write(b)
		return err == nil && rc.Flush() == nil
	}
	if !send(first) {
		return
	}
	for {
		select {
		case b, ok := <-ear:
			if !ok || !send(b) {
				return
			}
		case <-c.over:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (c *Channel) enter() (ear chan []byte, first []byte, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shut {
		return nil, nil, i18n.Err("stream_not_found")
	}
	if len(c.ears) >= channelEars {
		return nil, nil, i18n.Err("too_many_people_on_the_test_channel")
	}
	if c.stop == nil {
		if err := c.start(); err != nil {
			return nil, nil, err
		}
	}
	if c.rest != nil {
		c.rest.Stop()
	}
	ear = make(chan []byte, 256)
	c.ears[ear] = struct{}{}
	return ear, stream.Aligned(slices.Concat(c.recent...)), nil
}

func (c *Channel) leave(ear chan []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.ears, ear)
	if len(c.ears) > 0 || c.stop == nil {
		return
	}
	c.rest = time.AfterFunc(channelRest, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.ears) == 0 {
			c.quiet()
		}
	})
}

// give hands a piece to everybody. Who does not keep up is let go.
func (c *Channel) give(ctx context.Context, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil { // the next Liquidsoap may have begun
		return
	}
	c.recent = append(c.recent, b)
	n := 0
	for _, x := range c.recent {
		n += len(x)
	}
	for ; n > channelKbps*125*3; c.recent = c.recent[1:] {
		n -= len(c.recent[0])
	}
	for ear := range c.ears {
		select {
		case ear <- b:
		default:
			delete(c.ears, ear)
			close(ear)
		}
	}
}

// ---------------------------------------------------------------- its Liquidsoap

// start turns it on. With mu held.
func (c *Channel) start() error {
	a := c.e.app
	if a.channels.Add(1) > channelsMost {
		a.channels.Add(-1)
		return i18n.Err("too_many_test_channels")
	}
	dir, err := os.MkdirTemp(a.Path("tmp"), "channel")
	if err != nil {
		a.channels.Add(-1)
		return err
	}
	ctx, stop := context.WithDeadline(audio.Behind(a.ctx), c.Until) // the radio comes first
	pipe := filepath.Join(dir, "sound")
	var sound *os.File
	fail := func(err error) error {
		stop()
		if sound != nil {
			sound.Close()
		}
		os.RemoveAll(dir)
		a.channels.Add(-1)
		return err
	}
	if err = syscall.Mkfifo(pipe, 0o600); err != nil {
		return fail(err)
	}
	if sound, err = os.OpenFile(pipe, os.O_RDWR|syscall.O_NONBLOCK, 0); err != nil { // for writing too: it does not wait for the other end
		return fail(err)
	}
	script := filepath.Join(dir, "channel.liq")
	if err = os.WriteFile(script, []byte(liq.Channel(c.set, dir, filepath.Join(dir, "ls.sock"), pipe, channelKbps)), 0o600); err != nil {
		return fail(err)
	}
	cmd := audio.Command(ctx, "liquidsoap", script)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	said, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return fail(err)
	}
	moved := make(chan struct{}, 1)
	c.stop, c.dir, c.moved = stop, dir, moved
	go c.feed(ctx, stop, dir, moved)
	go func() {
		b := make([]byte, 4096)
		for {
			_ = sound.SetReadDeadline(time.Now().Add(20 * time.Second))
			n, err := io.ReadAtLeast(sound, b, len(b)/2)
			if err != nil {
				stop()
				return
			}
			c.give(ctx, slices.Clone(b[:n]))
		}
	}()
	go func() {
		last := ""
		for l := bufio.NewScanner(said); l.Scan(); {
			if n, err := strconv.Atoi(strings.TrimPrefix(l.Text(), "BEGINS ")); err == nil {
				c.mu.Lock()
				if c.dir == dir {
					c.on = n
				}
				c.mu.Unlock()
				select {
				case moved <- struct{}{}:
				default:
				}
			} else if l.Text() != "" {
				last = l.Text()
			}
		}
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			slog.Warn("a test channel stopped by itself", "station", c.e.id, "err", err, "said", last)
		}
		_ = fail(nil)
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.dir == dir { // it did not end because nobody listens: who does has to come in again
			c.stop, c.recent, c.on = nil, nil, -1
			for ear := range c.ears {
				delete(c.ears, ear)
				close(ear)
			}
		}
	}()
	return nil
}

// feed says what comes next, a couple of tracks ahead. After the last one it begins again.
func (c *Channel) feed(ctx context.Context, stop context.CancelFunc, dir string, moved <-chan struct{}) {
	i := 0
	for k := 0; ; k, i = k+1, i+1 {
		for {
			c.mu.Lock()
			on := c.on
			c.mu.Unlock()
			if i <= max(on, 0)+2 {
				break
			}
			select {
			case <-moved:
			case <-ctx.Done():
				return
			}
		}
		uri, err := c.uri(i)
		for n := 1; err != nil && n < len(c.tracks) && ctx.Err() == nil; n++ { // a file that is not there: the one after it
			slog.Warn("a track cannot be heard on the test channel", "station", c.e.id, "title", c.at(i).title, "err", err)
			i++
			uri, err = c.uri(i)
		}
		file := filepath.Join(dir, strconv.Itoa(k))
		if err != nil || os.WriteFile(file+".new", []byte(uri), 0o600) != nil || os.Rename(file+".new", file) != nil || ctx.Err() != nil {
			stop()
			return
		}
	}
}

func (c *Channel) at(k int) *channelTrack { return &c.tracks[k%len(c.tracks)] }

// uri is a track as the station would play it between the one before and the one after.
func (c *Channel) uri(k int) (string, error) {
	e, t, next := c.e, c.at(k), c.at(k+1)
	d, err := e.app.Driver(t.m.StorageID)
	if err != nil {
		return "", err
	}
	file, err := fetch(d, t.m.Path, 30*time.Second)
	if err != nil {
		return "", err
	}
	j, _, _ := e.jointOf(t.m, next.m, [2]bool{t.jingle, next.jingle}, e.planned(t.m, next.m, t.mix && next.mix))
	if k > 0 {
		was := c.at(k - 1)
		_, x, _ := e.jointOf(was.m, t.m, [2]bool{was.jingle, t.jingle}, e.planned(was.m, t.m, was.mix && t.mix))
		j.in, j.after, j.beats, j.before = x.in, x.after, x.beats, x.before
	} else if j.in+t.skip < j.out-10 {
		j.in += t.skip
	}
	meta := [][2]string{{"openregia_qid", strconv.Itoa(k)}, {"title", t.title}, {"artist", t.artist}}
	if t.jingle {
		meta = append(meta, [2]string{"openregia_jingle", "1"})
	}
	sound, _ := j.sound(t.m, c.set, t.jingle)
	return liq.Annotate(append(meta, sound...), file), nil
}

// Skip goes to the next track.
func (c *Channel) Skip() error {
	c.mu.Lock()
	dir, on := c.dir, c.stop != nil
	c.mu.Unlock()
	if !on {
		return i18n.Err("nobody_is_listening_to_the_test_channel")
	}
	if s, err := liq.Command(filepath.Join(dir, "ls.sock"), "openregia.skip"); err != nil || !strings.Contains(s, "OK") {
		return cmp.Or(err, fmt.Errorf("the channel said %q", s))
	}
	return nil
}

// ChannelState is what the page shows.
type ChannelState struct {
	*Channel
	Path      string `json:"path"`
	Listeners int    `json:"listeners"`
	Tracks    int    `json:"tracks"`
	Title     string `json:"title"` // of the track that plays
	Artist    string `json:"artist"`
}

func (c *Channel) State() ChannelState {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := ChannelState{Channel: c, Path: "/listen/" + c.e.Current().ShortName + "/" + c.Code, Listeners: len(c.ears), Tracks: len(c.tracks)}
	if c.on >= 0 {
		t := c.at(c.on)
		s.Title, s.Artist = cmp.Or(t.title, filepath.Base(t.m.Path)), t.artist
	}
	return s
}
