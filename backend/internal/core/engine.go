package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/storage"
	"openregia/internal/video"
)

// Engine puts a station on air: it starts Liquidsoap, keeps the queue, follows the schedule.
type Engine struct {
	app  *App
	id   uint
	chat chatRoom

	mu       sync.Mutex // queue, track on air and schedule
	mounts   atomic.Pointer[[]model.Mount]
	st       atomic.Pointer[model.Station] // read without waiting: the sound must not depend on how fast the database is
	now      *OnAir
	visible  *OnAir // last track shown to the public (jingles do not change it)
	sent     map[uint]model.QueueItem
	block    string
	dirtyAt  time.Time
	schedKey string
	fired    map[uint]time.Time
	remoteOn uint
	held     uint   // track interrupted by the live show: it must not count as on air again
	paused   *OnAir // the same track, when it goes on after the live show
	pausedAt time.Time
	silent   bool

	pmu       sync.Mutex  // process
	on        atomic.Bool // the process is alive; written with pmu held
	warming   sync.Mutex  // one preparation at a time
	cmd       *exec.Cmd
	want      bool
	runHash   string
	startedAt time.Time
	restarts  int
	plain     bool // the station's own Liquidsoap code stopped it twice: it goes on without
	lastErr   string
	exited    chan struct{}
	logw      *rotating

	lmu  sync.Mutex // live show
	live *Live

	vmu       sync.Mutex // video
	video     atomic.Pointer[video.Engine]
	camera    *video.Camera // of the host, while they are live from the browser
	delay     float64       // of the last camera that was in step with its sound: see video.Camera
	pageSent  bool          // people know that the video of the public page comes from here: see pageHere
	whole     bool          // while this camera is on, somebody needs the whole video from here: see Watch
	filmed    time.Time     // when the last camera went away
	videoOff  time.Time     // last moment the station was running
	probed    probed
	show      *filming     // the video of the live show in progress, when it is kept
	watchers  atomic.Int64 // people whose device draws the video: see Watch
	wholes    atomic.Int64 // those among them who cannot show a camera
	watchedAt atomic.Int64 // when the last one left, in milliseconds

	voting   voting           // for the next track
	mixes    map[uint]mixPlan // by item of the queue: what was planned after it. See mixFor
	hostTurn int              // how many times the automatic host talked: see HostWords

	quit chan struct{}
	once sync.Once
}

type OnAir struct {
	HistoryID    uint      `json:"history_id"`
	QID          uint      `json:"-"`
	SongID       string    `json:"song_id"`
	MediaID      *uint     `json:"media_id"`
	Title        string    `json:"title"`
	Artist       string    `json:"artist"`
	Album        string    `json:"album"`
	PlaylistID   *uint     `json:"playlist_id"`
	PlaylistName string    `json:"playlist"`
	StreamerID   *uint     `json:"streamer_id"`
	RequestID    *uint     `json:"request_id"`
	CampaignID   *uint     `json:"campaign_id"`
	AnnounceID   *uint     `json:"announce_id"`
	Host         bool      `json:"host"`
	StartedAt    time.Time `json:"started_at"`
	Duration     float64   `json:"duration"`
	Jingle       bool      `json:"is_jingle"`
	Live         bool      `json:"is_live"`
}

func newEngine(a *App, id uint) *Engine {
	e := &Engine{app: a, id: id, sent: map[uint]model.QueueItem{}, fired: map[uint]time.Time{}, quit: make(chan struct{})}
	e.st.Store(&model.Station{ID: id})
	e.Reload()
	return e
}

func (e *Engine) dir(parts ...string) string {
	return e.app.Path(append([]string{"stations", fmt.Sprint(e.id)}, parts...)...)
}
func (e *Engine) HLSDir() string     { return e.dir("hls") }
func (e *Engine) LogPath() string    { return e.dir("liquidsoap.log") }
func (e *Engine) ConfigPath() string { return e.dir("liquidsoap.liq") }
func (e *Engine) socket() string     { return e.dir("ls.sock") }
func (e *Engine) harborPort() int    { return e.app.Cfg.HarborBase + int(e.id) }

func (e *Engine) loc() *time.Location {
	if l, err := time.LoadLocation(e.st.Load().Timezone); err == nil && e.st.Load().Timezone != "" {
		return l
	}
	return time.UTC
}

// Reload reads the station again from the database and updates the streams.
func (e *Engine) Reload() {
	var st model.Station
	if err := e.app.DB.First(&st, e.id).Error; err != nil {
		return
	}
	e.st.Store(&st)
	var mounts []model.Mount
	e.app.DB.Where("station_id = ?", e.id).Order("is_default DESC, id").Find(&mounts)
	e.mounts.Store(&mounts)
	want := map[string]int{}
	if st.IsEnabled {
		for _, m := range mounts {
			want[st.ShortName+"/"+m.Name] = m.Bitrate
		}
		want[st.ShortName+"/"+masterMount] = 1411
	}
	e.app.Hub.Sync(e.id, want)
	e.app.syncRelayMounts(&st, mounts)
}

func (e *Engine) Station() model.Station { return *e.st.Load() }

// Mount finds a stream by name; without a name, the main one. Listeners come in even while the database is busy.
func (e *Engine) Mount(name string) *model.Mount {
	if l := e.mounts.Load(); l != nil {
		for _, m := range *l {
			if name == "" || m.Name == name {
				return &m
			}
		}
	}
	return nil
}

func (e *Engine) script() string {
	st := e.Station()
	if e.plain {
		st.Broadcast = withoutCode(st.Broadcast)
	}
	p := liq.Params{Station: &st, APIURL: fmt.Sprintf("http://%s/internal/%d", e.app.Cfg.InternalAddr, e.id), StreamPort: portOf(e.app.Cfg.StreamAddr), HarborPort: e.harborPort(),
		SocketPath: e.socket(), HLSDir: e.HLSDir(), Emergency: e.dir("emergency.m3u")}
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&p.Mounts)
	e.app.DB.Where("station_id = ?", e.id).Order("bitrate").Find(&p.HLS)
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&p.Relays)
	e.app.DB.Where("station_id = ? AND is_enabled AND source = ? AND remote_type <> 'playlist' AND remote_url <> ''", e.id, model.SourceRemote).Order("id").Find(&p.Remotes)
	if st.FallbackPath != "" {
		if _, err := os.Stat(st.FallbackPath); err == nil {
			p.Fallback = st.FallbackPath
		}
	}
	return liq.Generate(p)
}

func hashOf(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// NeedsRestart compares the running configuration with the one that would be generated
// now: no false alarms and no forgotten changes.
func (e *Engine) NeedsRestart() bool {
	e.pmu.Lock()
	run, h := e.cmd != nil, e.runHash
	e.pmu.Unlock()
	return run && h != hashOf(e.script())
}

// Running takes no locks: it can be called while holding e.mu too.
// Rule: whoever holds pmu may take mu, never the other way around, or everything locks up.
func (e *Engine) Running() bool { return e.on.Load() }

type ProcStatus struct {
	Running   bool       `json:"running"`
	Wanted    bool       `json:"wanted"`
	StartedAt *time.Time `json:"started_at"`
	Restarts  int        `json:"restarts"`
	LastError string     `json:"last_error"`
}

func (e *Engine) Status() ProcStatus {
	e.pmu.Lock()
	defer e.pmu.Unlock()
	s := ProcStatus{Running: e.cmd != nil, Wanted: e.want, Restarts: e.restarts, LastError: e.lastErr}
	if e.cmd != nil {
		t := e.startedAt
		s.StartedAt = &t
	}
	return s
}

// CheckScript has Liquidsoap validate the configuration before using it: a mistake in the
// custom code must not turn the radio off.
func (e *Engine) CheckScript() error {
	if err := os.MkdirAll(e.dir(), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(e.dir("emergency.m3u")); err != nil {
		_ = os.WriteFile(e.dir("emergency.m3u"), nil, 0o644)
	}
	tmp := e.dir("check.liq")
	if err := os.WriteFile(tmp, []byte(e.script()), 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "liquidsoap", "--check", tmp).CombinedOutput()
	if err != nil {
		s := string(out)
		if i := strings.LastIndex(s, "\nAt "); i >= 0 {
			s = s[i+1:]
		} else if i := strings.Index(s, "Error"); i >= 0 {
			s = s[i:]
		}
		return i18n.Err("invalid_audio_configuration_error", "error", strings.TrimSpace(s))
	}
	return nil
}

func (e *Engine) Start() error {
	if e.app.Cfg.DisableEngines {
		return errors.New("engines are disabled")
	}
	e.Reload()
	if !e.Station().IsEnabled {
		return i18n.Err("the_station_is_disabled")
	}
	e.pmu.Lock()
	defer e.pmu.Unlock()
	e.want = true
	if e.cmd != nil {
		return nil
	}
	e.plain = false
	return e.spawn()
}

func withoutCode(b model.BroadcastConfig) model.BroadcastConfig {
	b.CustomTop, b.CustomBeforeFade, b.CustomBeforeLive, b.CustomBeforeOutput, b.CustomBottom = "", "", "", "", ""
	return b
}

func (e *Engine) spawn() error { // with pmu held
	if err := os.MkdirAll(e.dir(), 0o755); err != nil {
		return err
	}
	os.RemoveAll(e.HLSDir()) // segments of renamed or deleted streams do not stay on disk
	_ = os.MkdirAll(e.HLSDir(), 0o755)
	os.Remove(e.socket())
	e.writeEmergency()
	s := e.script()
	if err := os.WriteFile(e.ConfigPath(), []byte(s), 0o600); err != nil {
		return err
	}
	if e.logw == nil {
		e.logw = &rotating{path: e.LogPath(), max: 8 << 20}
	}
	cmd := exec.Command("liquidsoap", e.ConfigPath())
	cmd.Dir = e.dir()
	cmd.Stdout, cmd.Stderr = e.logw, e.logw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		e.lastErr = i18n.Pack(err)
		return err
	}
	e.cmd, e.runHash, e.startedAt, e.exited = cmd, hashOf(s), time.Now(), make(chan struct{})
	e.on.Store(true)
	e.mu.Lock()
	e.schedKey, e.remoteOn = "", 0
	e.app.DB.Model(&model.QueueItem{}).Where("station_id = ? AND sent", e.id).Update("sent", false)
	e.mu.Unlock()
	go e.wait(cmd, e.exited)
	e.announce("station_online")
	return nil
}

func (e *Engine) wait(cmd *exec.Cmd, done chan struct{}) {
	err := cmd.Wait()
	close(done)
	e.pmu.Lock()
	up := time.Since(e.startedAt)
	e.cmd = nil
	e.on.Store(false)
	again := e.want
	if again {
		e.restarts++
		e.lastErr = i18n.Note("liquidsoap_stopped_on_its_own_after", "duration", up.Round(time.Second), "error", err)
		slog.Error("liquidsoap ended", "station", e.id, "err", err)
		if b := e.Station().Broadcast; !e.plain && e.restarts > 1 && up < 20*time.Second && b != withoutCode(b) {
			e.plain = true
			e.lastErr = i18n.Note("on_air_without_your_liquidsoap_code")
		}
	}
	n := e.restarts
	e.pmu.Unlock()
	e.closeSong()
	e.announce("station_offline")
	if !again {
		return
	}
	delay := time.Duration(min(2<<min(n, 4), 30)) * time.Second
	if up > 5*time.Minute {
		delay = time.Second
	}
	select {
	case <-time.After(delay):
	case <-e.quit:
		return
	}
	e.pmu.Lock()
	defer e.pmu.Unlock()
	if e.want && e.cmd == nil {
		if err := e.spawn(); err != nil {
			slog.Error("restart failed", "station", e.id, "err", err)
		}
	}
}

func (e *Engine) StopProc() {
	e.pmu.Lock()
	e.want = false
	cmd, done := e.cmd, e.exited
	e.restarts, e.lastErr = 0, ""
	e.pmu.Unlock()
	e.KickLive(0)
	if cmd == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
	}
}

// Restart applies the new configuration. Listeners stay connected to OpenRegia.
func (e *Engine) Restart() error {
	if err := e.CheckScript(); err != nil {
		return err
	}
	e.StopProc()
	for range 50 { // waits until wait() has finished recording the stop
		if !e.Running() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return e.Start()
}

func (e *Engine) shutdown() {
	e.once.Do(func() { close(e.quit) })
	e.stopVideo()
	e.StopProc()
}

func (e *Engine) announce(trigger string) {
	go func() {
		e.app.Bus.Publish(e.id, "status", e.Status(), false)
		e.publish()
		e.app.Fire(e.id, trigger, nil)
	}()
}

func (e *Engine) logf(f string, a ...any) {
	if e.logw != nil {
		fmt.Fprintf(e.logw, time.Now().Format("2006/01/02 15:04:05")+" [openregia:3] "+f+"\n", a...)
	}
}

func (e *Engine) command(c string) (string, error) { return liq.Command(e.socket(), c) }

// writeEmergency saves a list of tracks that Liquidsoap can play on its own.
func (e *Engine) writeEmergency() {
	var ms []model.Media
	e.app.DB.Raw(`SELECT DISTINCT m.* FROM media m JOIN playlist_media pm ON pm.media_id = m.id JOIN playlists p ON p.id = pm.playlist_id
		WHERE p.station_id = ? AND p.is_enabled AND NOT p.is_jingle AND p.type = 'default' LIMIT 500`, e.id).Scan(&ms)
	b := &strings.Builder{}
	b.WriteString("#EXTM3U\n")
	for _, m := range ms {
		if d, err := e.app.Driver(m.StorageID); err == nil {
			if p, ok := storage.Ready(d, m.Path); ok {
				b.WriteString(p + "\n")
			}
		}
	}
	tmp := e.dir(".emergency.tmp")
	if os.WriteFile(tmp, []byte(b.String()), 0o644) == nil {
		_ = os.Rename(tmp, e.dir("emergency.m3u"))
	}
}

// ---------------------------------------------------------------- main loop

// safely keeps an unexpected error inside the station that caused it: the others go on.
func (e *Engine) safely(f func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("internal error in the station", "station", e.id, "err", r, "stack", string(debug.Stack()))
		}
	}()
	f()
}

// locked runs f with the station locked and always unlocks it, even after an error.
func (e *Engine) locked(f func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f()
}

func (e *Engine) loop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-e.quit:
			return
		case <-t.C:
			if e.Running() {
				e.safely(e.tick)
				e.safely(e.poll)
			}
			if n%3 == 0 {
				e.safely(e.SyncVideo)
			}
			if n%600 == 599 && e.Running() {
				e.writeEmergency()
			}
		}
	}
}

// MarkDirty signals that playlists or times have changed: the queue will be recalculated.
func (e *Engine) MarkDirty() { e.mu.Lock(); e.dirtyAt = time.Now(); e.mu.Unlock() }

func (e *Engine) tick() {
	var (
		rid, oldRemote         uint
		refresh, live, changed bool
		first                  []*model.QueueItem
	)
	e.locked(func() {
		now := time.Now()
		local := now.In(e.loc())
		pls := e.playlists()
		var keys []string
		var interrupt *model.Playlist
		var remote *model.Playlist
		remoteSched := false
		for _, pl := range pls {
			it, occ, ok := schedule.Current(pl.Schedule, local)
			_ = it
			if ok {
				keys = append(keys, fmt.Sprintf("%d@%d", pl.ID, occ.Start.Unix()))
			}
			if pl.Source == model.SourceRemote && pl.RemoteType != "playlist" {
				if s := len(pl.Schedule) > 0; (ok || !s) && (remote == nil || (s && !remoteSched) || (s == remoteSched && pl.Weight > remote.Weight)) {
					remote, remoteSched = pl, s
				}
				continue
			}
			if !pl.Interrupt || pl.Type == model.PlaylistAdvanced {
				continue
			}
			var start time.Time
			switch {
			case pl.Type == model.PlaylistPerHour && (ok || len(pl.Schedule) == 0):
				start = time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), pl.PerHourMinute, 0, 0, local.Location())
			case pl.Type == model.PlaylistDefault && ok:
				start = occ.Start
			}
			if !start.IsZero() && !local.Before(start) && local.Sub(start) < 30*time.Second && !e.fired[pl.ID].Equal(start) {
				e.fired[pl.ID] = start
				interrupt = pl
			}
		}
		sort.Strings(keys)
		key := strings.Join(keys, ",") + " "
		changed = e.schedKey != "" && key != e.schedKey
		e.schedKey = key
		if !e.dirtyAt.IsZero() && now.Sub(e.dirtyAt) > 700*time.Millisecond {
			e.dirtyAt = time.Time{}
			changed = true
		}
		if remote != nil {
			rid = remote.ID
		}
		oldRemote = e.remoteOn
		e.remoteOn = rid
		if interrupt != nil {
			// The queue prepared in advance may already hold the tracks of this time slot: give them back first.
			refresh = e.clearAuto(true)
			p := e.planner(pls, e.rows())
			for _, k := range p.fromPlaylist(interrupt, now, 0) {
				var m model.Media
				if k.Item.MediaID == 0 || e.app.DB.First(&m, k.Item.MediaID).Error != nil {
					continue
				}
				q := e.itemFor(&m, k.Playlist)
				q.Manual, q.Log = true, []string{fmt.Sprintf("Playlist “%s”: interrupts at its scheduled time", interrupt.Name)}
				e.app.DB.Model(&model.PlaylistMedia{}).Where("id = ?", k.Item.RowID).Update("pending", false)
				first = append(first, q)
			}
			if len(first) == 0 {
				e.fill()
			}
		} else if changed {
			refresh = e.recalc(false)
		}
		live = e.isLive()
	})

	if oldRemote != rid {
		e.switchRemote(oldRemote, rid)
	}
	switch {
	case len(first) > 0:
		if err := e.PlayFirst(first, !live && rid == 0); err != nil {
			slog.Warn("interruption failed", "station", e.id, "err", err)
		}
	case refresh:
		_, _ = e.command("openregia.refresh")
	}
	if changed || len(first) > 0 {
		e.publish()
		e.app.Bus.Publish(e.id, "queue", nil, false)
	}
}

// recalc generates the automatic choices again. The track already handed to Liquidsoap is
// withdrawn only if there is time to prepare another one. With e.mu held.
func (e *Engine) recalc(force bool) (refresh bool) {
	left := time.Until(e.currentEnd()) - e.overlap(false)
	recalled := e.clearAuto(force || left > 10*time.Second)
	e.fill()
	return recalled
}

func (e *Engine) switchRemote(from, to uint) {
	if to != 0 {
		_, _ = e.command(fmt.Sprintf("openregia.remote_%d_on", to))
	}
	if from != 0 {
		// The AutoDJ was stopped halfway through an old track: it starts again from one chosen now.
		e.mu.Lock()
		e.recalc(true)
		e.mu.Unlock()
		_, _ = e.command("openregia.refresh")
		e.waitPrepared()
		_, _ = e.command("openregia.skip")
		time.Sleep(300 * time.Millisecond)
		_, _ = e.command(fmt.Sprintf("openregia.remote_%d_off", from))
	}
}

func (e *Engine) waitPrepared() bool {
	for range 40 {
		if s, err := e.command("openregia.prepared"); err == nil && strings.TrimSpace(s) != "0" {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

// PlayFirst puts the items at the top of the queue and, on request, skips the track on air.
// It is the only way for "play now", "play next" and interruptions.
func (e *Engine) PlayFirst(items []*model.QueueItem, skip bool) error {
	if !e.Running() {
		return i18n.Err("the_station_isnt_on_air")
	}
	e.mu.Lock()
	e.clearAuto(true)
	var minPos *int
	e.app.DB.Model(&model.QueueItem{}).Where("station_id = ?", e.id).Select("min(position)").Scan(&minPos)
	base := 1
	if minPos != nil {
		base = *minPos
	}
	for i, q := range items {
		q.StationID, q.Position, q.Manual, q.PlayAt = e.id, base-len(items)+i, true, time.Now()
		if err := e.app.DB.Create(q).Error; err != nil {
			e.mu.Unlock()
			return err
		}
	}
	e.fill()
	e.mu.Unlock()
	if _, err := e.command("openregia.refresh"); err != nil {
		return err
	}
	if skip {
		if !e.waitPrepared() {
			return i18n.Err("the_track_wasnt_prepared_in_time")
		}
		if _, err := e.command("openregia.skip"); err != nil {
			return err
		}
	}
	e.app.Bus.Publish(e.id, "queue", nil, false)
	return nil
}

func (e *Engine) Skip() error {
	if !e.Running() {
		return i18n.Err("the_station_isnt_on_air")
	}
	if e.isLive() {
		return i18n.Err("a_live_show_is_on_disconnect")
	}
	e.dropEarly()
	if !e.waitPrepared() {
		return i18n.Err("theres_no_next_track_ready_check")
	}
	_, err := e.command("openregia.skip")
	return err
}

// dropEarly leaves out an announcement already prepared for later: skipping a track would make it tell the wrong time.
func (e *Engine) dropEarly() {
	var q model.QueueItem
	if e.app.DB.Where("station_id = ? AND sent AND announce_id IS NOT NULL AND play_at > ?", e.id, time.Now().Add(90*time.Second)).Order("position, id").First(&q).Error == nil {
		_ = e.QueueRemove(q.ID)
	}
}

// QueueRemove takes an item out of the queue, even if Liquidsoap already has it.
func (e *Engine) QueueRemove(id uint) error {
	e.mu.Lock()
	var q model.QueueItem
	if err := e.app.DB.Where("station_id = ?", e.id).First(&q, id).Error; err != nil {
		e.mu.Unlock()
		return err
	}
	// Whoever removes a track does not want it right back: it stays "played" for this round.
	e.app.DB.Delete(&q)
	if q.RequestID != nil {
		e.app.DB.Model(&model.SongRequest{}).Where("id = ?", *q.RequestID).Update("played_at", time.Now())
	}
	e.fill()
	e.mu.Unlock()
	if q.Sent {
		_, _ = e.command("openregia.refresh")
	}
	return nil
}

func (e *Engine) QueueClear() {
	e.mu.Lock()
	for _, q := range e.rows() {
		e.restore(q)
	}
	e.fill()
	e.mu.Unlock()
	_, _ = e.command("openregia.refresh")
}

func (e *Engine) QueueMove(ids []uint) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, id := range ids {
		e.app.DB.Model(&model.QueueItem{}).Where("id = ? AND station_id = ? AND NOT sent", id, e.id).Updates(map[string]any{"position": i + 1, "manual": true})
	}
	e.fill()
}

func (e *Engine) Queue() []model.QueueItem {
	e.mu.Lock()
	if e.Running() {
		e.fill()
	}
	q := e.rows()
	e.mu.Unlock()
	for i := range q {
		if q[i].Playlist != nil {
			q[i].Source = q[i].Playlist.Name
		}
	}
	return q
}

// QueueAfter puts a recorded link right after a track of the queue. The tracks around it do not change any more: the
// words are about them.
func (e *Engine) QueueAfter(m *model.Media, id uint) error {
	e.mu.Lock()
	rows := e.rows()
	at := slices.IndexFunc(rows, func(r model.QueueItem) bool { return r.ID == id })
	if at < 0 {
		e.mu.Unlock()
		return i18n.Err("that_track_is_no_longer_in_the_queue")
	}
	q := e.itemFor(m, nil)
	q.StationID, q.Position, q.Manual, q.IsJingle, q.PlayAt, q.Log = e.id, rows[at].Position+1, true, true, time.Now(), []string{i18n.Note("a_link_recorded_for_this_point")}
	recall := false
	for i, r := range rows {
		up := map[string]any{}
		if i > at {
			up["position"] = r.Position + 1 + i - at
		}
		if i <= at+1 {
			up["manual"] = true
		}
		if r.Sent && i > at { // already loaded: it goes back, or it would play before the link
			recall = true
		}
		if len(up) > 0 {
			e.app.DB.Model(&model.QueueItem{}).Where("id = ?", r.ID).Updates(up)
		}
	}
	err := e.app.DB.Create(q).Error
	if recall {
		e.app.DB.Model(&model.QueueItem{}).Where("station_id = ? AND sent", e.id).UpdateColumn("sent", false)
	}
	e.fill()
	e.mu.Unlock()
	if recall {
		_, _ = e.command("openregia.refresh")
	}
	e.app.Bus.Publish(e.id, "queue", nil, false)
	return err
}

func (e *Engine) QueueMedia(m *model.Media, how string) error {
	q := e.itemFor(m, nil)
	switch how {
	case "now":
		q.Log = []string{i18n.Note("chosen_by_hand_right_away")}
		return e.PlayFirst([]*model.QueueItem{q}, !e.isLive())
	case "next":
		q.Log = []string{i18n.Note("chosen_by_hand_next_track")}
		return e.PlayFirst([]*model.QueueItem{q}, false)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	pos := 0
	rows := e.rows()
	for _, r := range rows { // after the other manual choices, before the automatic ones
		if (r.Manual || r.Sent) && r.Position > pos {
			pos = r.Position
		}
	}
	e.app.DB.Model(&model.QueueItem{}).Where("station_id = ? AND position > ?", e.id, pos).Update("position", modelExpr("position + 1"))
	q.StationID, q.Position, q.Manual, q.PlayAt, q.Log = e.id, pos+1, true, time.Now(), []string{i18n.Note("added_to_the_queue_by_hand")}
	err := e.app.DB.Create(q).Error
	e.fill()
	return err
}

// ---------------------------------------------------------------- internal API for Liquidsoap

func (a *App) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	h := func(fn func(e *Engine, body []byte) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var id uint
			fmt.Sscan(r.PathValue("id"), &id)
			a.emu.RLock()
			e := a.engines[id]
			a.emu.RUnlock()
			if e == nil || !eq(r.Header.Get("X-OpenRegia-Key"), e.Station().ApiSecret) {
				http.Error(w, "no", http.StatusForbidden)
				return
			}
			b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			io.WriteString(w, fn(e, b))
		}
	}
	mux.HandleFunc("POST /internal/{id}/next", h(func(e *Engine, _ []byte) string { return e.next() }))
	mux.HandleFunc("POST /internal/{id}/feedback", h(func(e *Engine, b []byte) string { e.feedback(b); return "ok" }))
	mux.HandleFunc("POST /internal/{id}/silence", h(func(e *Engine, b []byte) string { e.silence(bytes.Contains(b, []byte("true"))); return "ok" }))
	return mux
}

func (e *Engine) silence(on bool) {
	e.mu.Lock()
	was := e.silent
	e.silent = on
	skip := e.st.Load().Broadcast.SilenceSkip && on
	secs := e.st.Load().Broadcast.SilenceSeconds
	e.mu.Unlock()
	if was == on {
		return
	}
	e.app.Bus.Publish(e.id, "silence", map[string]any{"on": on}, false)
	if on {
		e.logf("Silence on air for more than %.0f seconds", secs)
		e.app.Fire(e.id, "silence", nil)
		e.app.Tell(e.id, "broadcast", func(l string) string { return "🔇 " + e.Station().Name + ": " + i18n.T(l, "silence_on_air") })
		if skip && !e.isLive() {
			_ = e.Skip()
		}
	} else {
		e.app.Fire(e.id, "silence_end", nil)
		e.app.Tell(e.id, "broadcast", func(l string) string { return "✅ " + e.Station().Name + ": " + i18n.T(l, "the_sound_is_back") })
	}
}

// ---------------------------------------------------------------- log files with rotation

type rotating struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	n    int64
	part []byte
}

// Lines that Liquidsoap keeps repeating and that would hide the useful ones.
var logNoise = [][]byte{[]byte("[server:3]"), []byte("Content type is "), []byte("content-type for ")}

func (r *rotating) filter(b []byte) []byte {
	r.part = append(r.part, b...)
	var out []byte
	for {
		i := bytes.IndexByte(r.part, 0x0a)
		if i < 0 {
			break
		}
		line := r.part[:i+1]
		r.part = r.part[i+1:]
		if !slices.ContainsFunc(logNoise, func(n []byte) bool { return bytes.Contains(line, n) }) {
			out = append(out, line...)
		}
	}
	return out
}

func (r *rotating) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	size := len(b)
	if b = r.filter(b); len(b) == 0 {
		return size, nil
	}
	if r.f == nil || r.n > r.max {
		if r.f != nil {
			r.f.Close()
			_ = os.Rename(r.path, r.path+".1")
		}
		_ = os.MkdirAll(filepath.Dir(r.path), 0o755)
		f, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return size, nil
		}
		r.f, r.n = f, 0
		if fi, err := f.Stat(); err == nil {
			r.n = fi.Size()
		}
	}
	n, _ := r.f.Write(b)
	r.n += int64(n)
	return size, nil
}
