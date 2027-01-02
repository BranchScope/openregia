package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/stream"
	"openregia/internal/video"
)

// Engine puts a station on air: it starts Liquidsoap, keeps the queue, follows the schedule.
type Engine struct {
	app  *App
	id   uint
	chat chatRoom

	// These are read without waiting: the sound must not depend on how fast the database is.
	st      atomic.Pointer[model.Station]
	mounts  atomic.Pointer[[]model.Mount]
	seasons atomic.Pointer[[]model.Season] // the special periods: see season.go
	breaks  atomic.Pointer[[]showBreak]    // the shows that are on a break: see breaks.go
	planB   planDesk                       // what goes on air when a host is not there: see planb.go
	shift   shiftDesk                      // the sheet of the show that is live: see shiftlog.go
	zone    atomic.Pointer[time.Location]
	refused atomic.Pointer[[]*regexp.Regexp] // players that may not listen

	plan      kept[[]*model.Playlist]
	clocks    kept[[]*model.Clock]
	ranks     kept[[]float64]                 // how the energy of the library is spread
	joints    kept[map[[2]uint]model.Passage] // those that somebody fixed
	lives     kept[[]model.LiveVideo]
	opus      stream.Opus // the sound of the calls
	line      voiceline
	signMu    sync.Mutex
	sign      airSign // what the carrier knows
	calls     kept[[]model.BotCall]
	computers kept[int64] // how many are registered to make the videos
	relays    kept[[]model.Relay]
	djs       kept[[]model.Streamer] // for when the database is away, as the next two
	webhooks  kept[[]model.Webhook]
	automatic kept[[]model.Automation]
	hls       atomic.Pointer[stream.HLS] // the automatic quality
	songs     kept[airing]
	pastSongs kept[[]SongView]
	past      atomic.Pointer[keeping]
	pastMu    sync.Mutex
	fitting   sync.Mutex // one at a time makes the openings again
	crowd     crowd
	visitors  siteGate // which sites may have the station

	mu       sync.Mutex // queue, track on air and schedule
	now      *OnAir
	visible  *OnAir // last track shown to the public (jingles do not change it)
	sent     map[uint]model.QueueItem
	spares   []spare          // what plays while the database is away: see spares.go
	spareID  uint             // the number of the last one
	unheard  map[[2]uint]bool // playlist and track of what was passed over because the storage did not answer
	block    string
	dirtyAt  time.Time
	schedKey string
	fired    map[uint]time.Time
	struck   time.Time // the last moment of the clock that came on the dot
	remoteOn uint
	held     uint   // track interrupted by the live show: it must not count as on air again
	paused   *OnAir // the same track, when it goes on after the live show
	pausedAt time.Time
	silent   bool
	desk     desk // of who is live from the Studio

	pmu       sync.Mutex  // process
	on        atomic.Bool // the process is alive; written with pmu held
	again     atomic.Bool // it is off because it starts again
	warming   sync.Mutex  // one preparation at a time
	looking   sync.Mutex  // one look ahead at a time
	cmd       *exec.Cmd
	want      bool
	failed    bool // the last time it could not even begin
	runHash   string
	startedAt time.Time
	restarts  int
	inARow    int  // the times it stopped without staying up for a while
	plain     bool // the station's own Liquidsoap code stopped it twice: it goes on without
	lastErr   string
	exited    chan struct{}
	logw      *rotating

	lmu  sync.Mutex // live show
	live *Live

	vmu       sync.Mutex // video
	video     atomic.Pointer[video.Engine]
	seen      atomic.Pointer[Seen]
	knocks    newest                 // who sends from a video program while the station starts
	relief    atomic.Pointer[Relief] // who comes next: see guard.go
	paces     paces                  // guarded by vmu
	camera    *video.Camera          // of the host, while they are live from the browser
	delay     float64                // of the last camera that was in step with its sound: see video.Camera
	delayHeld float64                // with how much reserve
	pageSent  bool                   // people know that the video of the public page comes from here: see pageHere
	whole     bool                   // while this camera is on, somebody needs the whole video from here: see Watch
	filmed    time.Time              // when the last camera went away
	videoOff  time.Time              // last moment the station was running
	probed    probed
	show      *filming     // the video of the live show in progress, when it is kept
	keeping   sync.Mutex   // one video of a show at a time goes to the storage
	watchers  atomic.Int64 // people whose device draws the video: see Watch
	wholes    atomic.Int64 // those among them who cannot show a camera
	watchedAt atomic.Int64 // when the last one left, in milliseconds

	quiz     quiz
	room     room
	venue    venue
	goals    goals
	support  support
	card     card    // what the video shows over the picture. See cards.go
	sharing  sharing // the show of another radio
	taken    kept[[]*model.TakenShow]
	advice   kept[*Advice]
	forecast kept[*Forecast]
	low      lowWatch          // the minutes with too few people
	month    kept[*Month]      // the one in progress
	mailing  sync.Mutex        // the weekly letter leaves
	refusals int               // of the mail server, one after the other
	quoting  sync.Mutex        // one quote at a time takes a number
	numbers  kept[*Figures]    // for who may become a sponsor
	year     kept[*Year]       // the one in progress: see year.go
	seasonMu sync.Mutex        // one at a time tells which ones begin
	voting   voting            // for the next track
	mixes    map[uint]mixPlan  // by item of the queue: what was planned after it. See mixFor
	local    map[uint]*localAd // the ad that was handed over with its versions, by item
	airing   *stream.Local     // the one on air
	airingID uint              // its item
	localMu  sync.Mutex        // one at a time prepares them
	spans    map[uint]span     // by item too: what of its file goes on air
	gone     atomic.Bool       // somebody else has its listeners: see leave
	offAt    atomic.Int64      // since when it is silent by itself: see tellTeam
	away     atomic.Pointer[comeback]
	count    uint64 // which count the places in the broadcast belong to. It goes on after an update

	// While nobody listens: see nap.go.
	channel atomic.Pointer[Channel] // the test channel that is open
	nap     atomic.Pointer[nap]
	napping sync.Mutex                    // it falls asleep or wakes up
	rising  atomic.Pointer[chan struct{}] // closed when there is something to hear
	first   atomic.Pointer[dream]         // what Liquidsoap begins with
	needed  time.Time                     // the last moment somebody did; only for the loop
	duties  kept[[]string]

	hostTurn int // how many times the automatic host talked: see HostWords

	// The sounds set by ear: see ownsound.go.
	owns      atomic.Pointer[map[string]*stream.Own] // by address
	languages languages
	match     matchNow
	earMu     sync.Mutex
	told      map[string]string // what Liquidsoap heard last. nil: it is off

	quit chan struct{}
	once sync.Once

	air       *tape         // what records all that goes on air. Only for the loop: see airlog.go
	recording atomic.Value  // what it is doing
	recorded  atomic.Int64  // the moment it has got to, in milliseconds
	dry       atomic.Int64  // how many times in a row there was nothing to play
	dryAt     atomic.Int64  // and when the last one was, in milliseconds
	looped    chan struct{} // closed when the loop is over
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

	Dedication *Dedication `json:"dedication"`
	Show       *Pieces     `json:"show,omitempty"` // recorded in pieces: see prepared.go
}

func newEngine(a *App, id uint) *Engine {
	e := &Engine{app: a, id: id, sent: map[uint]model.QueueItem{}, fired: map[uint]time.Time{}, quit: make(chan struct{}), looped: make(chan struct{}), count: rand.Uint64() | 1}
	e.st.Store(&model.Station{ID: id})
	e.opus.Master = e.master
	e.Reload()
	e.resume()
	return e
}

func (e *Engine) dir(parts ...string) string {
	return e.app.Path(append([]string{"stations", strconv.FormatUint(uint64(e.id), 10)}, parts...)...)
}
func (e *Engine) LogPath() string    { return e.dir("liquidsoap.log") }
func (e *Engine) ConfigPath() string { return e.dir("liquidsoap.liq") }
func (e *Engine) socket() string     { return e.dir("ls.sock") }
func (e *Engine) harborPort() int    { return e.app.Cfg.HarborBase + int(e.id) }

// Loc is the time zone of the station.
func (e *Engine) Loc() *time.Location {
	name := e.st.Load().Timezone
	if z := e.zone.Load(); z != nil && z.String() == name {
		return z
	}
	z, err := time.LoadLocation(name) // from the disk
	if err != nil {
		return time.UTC
	}
	e.zone.Store(z)
	return z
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
	e.app.RenewSpares()
	e.readPeriods()
	e.readPlans()
	e.refused.Store(playersLike(st.Access.BannedAgents))
	e.syncSites(&st)
	e.relays.forget()
	e.duties.forget()
	e.songs.forget()
	want := map[string]int{}
	if st.IsEnabled {
		for _, m := range mounts {
			want[st.ShortName+"/"+m.Name] = m.Bitrate
		}
		want[st.ShortName+"/"+masterMount] = e.hz().Kbps()
	}
	e.syncOwns(&st, mounts)
	lazy := e.onDemand(&st, mounts)
	e.syncLanguages(&st, want, lazy)
	e.app.Hub.Sync(e.id, want, lazy)
	if m := e.app.Hub.Mount(st.ShortName + "/" + masterMount); m != nil {
		m.SetHz(stream.Hz(st.Broadcast.Hz()))
	}
	if hz := e.hz(); slices.ContainsFunc(mounts, func(m model.Mount) bool { return !introFits(m, hz) }) {
		go e.safely(func() { e.fitIntros(mounts, hz) })
	}
	e.syncHLS(&st)
	e.syncPast(&st, mounts)
	if e.Running() {
		go e.safely(e.tellEars)
	}
	e.app.syncRelayMounts(&st, mounts)
}

func (e *Engine) Station() model.Station { return *e.st.Load() }

// Current is the same, without copying it: only to be read. When somebody changes the station, it is another one.
func (e *Engine) Current() *model.Station { return e.st.Load() }

// Mount finds a stream by name; without a name, the main one. Listeners come in even while the database is busy.
func (e *Engine) Mount(name string) *model.Mount {
	l := e.Mounts()
	if name == "" {
		l = e.onAir(slices.DeleteFunc(slices.Clone(l), func(m model.Mount) bool { return m.OnlySupporters }))
	}
	for _, m := range l {
		if name == "" || m.Name == name {
			return &m
		}
	}
	return nil
}

// onAir leaves out the addresses that have no sound yet, because the station did not apply the changes: they would be silence for
// who presses play. When none has any, they all stay.
func (e *Engine) onAir(l []model.Mount) []model.Mount {
	st := e.st.Load()
	var out []model.Mount
	for _, m := range l {
		if m.CustomURL != "" || e.app.Hub.Speaks(st.ShortName+"/"+m.Name) {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return l
	}
	return out
}

// Mounts are the streams of the station, the main one first.
func (e *Engine) Mounts() []model.Mount {
	if l := e.mounts.Load(); l != nil {
		return *l
	}
	return nil
}

func (e *Engine) script() string {
	st := e.Station()
	if e.plain {
		st.Broadcast = withoutCode(st.Broadcast)
	}
	p := liq.Params{Station: &st, APIURL: fmt.Sprintf("http://%s/internal/%d", e.app.Cfg.InternalAddr, e.id), StreamPort: portOf(e.app.Cfg.StreamAddr), HarborPort: e.harborPort(),
		SocketPath: e.socket(), Emergency: e.dir("emergency.m3u")}
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&p.Mounts)
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&p.Relays)
	also, _ := waking(e.Seasons(), time.Now()) // a relay that a special period turns on has to be there from before
	e.app.DB.Where("station_id = ? AND (is_enabled OR id IN ?) AND source = ? AND remote_type <> 'playlist' AND remote_url <> ''", e.id, also, model.SourceRemote).Order("id").Find(&p.Remotes)
	if st.FallbackPath != "" {
		if _, err := os.Stat(st.FallbackPath); err == nil {
			p.Fallback = st.FallbackPath
		}
	}
	p.Wait = e.away.Load() != nil
	return liq.Generate(p)
}

// hashOf tells two configurations apart. Whether it had to wait for its turn when it started makes no difference, and
// neither does what can change while it runs.
func hashOf(s string) string {
	h := sha256.Sum256([]byte(strings.Replace(liq.Settled(s), "openregia_wait = ref(true)", "openregia_wait = ref(false)", 1)))
	return hex.EncodeToString(h[:])
}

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
// A station that sleeps is running too: see nap.go.
func (e *Engine) Running() bool { return e.on.Load() || e.nap.Load() != nil }

type ProcStatus struct {
	Running   bool       `json:"running"`
	Wanted    bool       `json:"wanted"`
	StartedAt *time.Time `json:"started_at"`
	Restarts  int        `json:"restarts"`
	LastError string     `json:"last_error"`
	Asleep    bool       `json:"asleep"` // nobody listens: it wakes up with the first who arrives
}

func (e *Engine) Status() ProcStatus {
	e.pmu.Lock()
	defer e.pmu.Unlock()
	asleep := e.nap.Load() != nil
	s := ProcStatus{Running: e.cmd != nil || asleep, Wanted: e.want, Restarts: e.restarts, LastError: e.lastErr, Asleep: asleep}
	if s.Running {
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
	if e.cmd != nil || e.nap.Load() != nil {
		return nil
	}
	e.plain = false
	return e.spawn()
}

func withoutCode(b model.BroadcastConfig) model.BroadcastConfig {
	b.CustomTop, b.CustomBeforeFade, b.CustomBeforeLive, b.CustomBeforeOutput, b.CustomBottom = "", "", "", "", ""
	return b
}

func (e *Engine) spawn() (err error) { // with pmu held
	defer func() { e.failed = err != nil }()
	if err := os.MkdirAll(e.dir(), 0o755); err != nil {
		return err
	}
	os.RemoveAll(e.dir("hls")) // up to 1.10 its pieces were there
	os.Remove(e.socket())
	e.writeEmergency()
	e.earMu.Lock()
	defer e.earMu.Unlock()
	e.tidyFallbacks()
	s, ears := e.script(), e.ears()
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
	e.told = ears
	e.on.Store(true)
	e.mu.Lock()
	e.schedKey, e.remoteOn = "", 0
	e.silent = false // the new one tells only when the silence begins: that of the one before would never end
	e.sharedReset()
	e.app.DB.Model(&model.QueueItem{}).Where("station_id = ? AND sent", e.id).Update("sent", false)
	e.mu.Unlock()
	go e.wait(cmd, e.exited)
	go e.safely(e.lookAhead)
	if e.away.Load() == nil && e.nap.Load() == nil {
		e.announce("station_online")
	}
	return nil
}

func (e *Engine) wait(cmd *exec.Cmd, done chan struct{}) {
	err := cmd.Wait()
	close(done)
	e.pmu.Lock()
	up := time.Since(e.startedAt)
	e.cmd = nil
	e.on.Store(false)
	asleep := e.nap.Load() != nil
	again := e.want && !asleep
	if again {
		e.restarts++
		go e.safely(func() { e.shiftTrouble(TroubleEngine, "", true) })
		e.lastErr = i18n.Note("liquidsoap_stopped_on_its_own_after", "duration", up.Round(time.Second), "error", err)
		slog.Error("liquidsoap ended", "station", e.id, "err", err)
		if b := e.Station().Broadcast; !e.plain && e.restarts > 1 && up < 20*time.Second && b != withoutCode(b) {
			e.plain = true
			e.lastErr = i18n.Note("on_air_without_your_liquidsoap_code")
		}
	}
	if e.inARow++; up > 5*time.Minute {
		e.inARow = 1
	}
	n := e.inARow
	e.pmu.Unlock()
	if !e.gone.Load() && e.away.Load() == nil && !asleep { // for who listens it goes on
		e.closeSong()
		e.announce("station_offline")
	}
	if !again {
		return
	}
	select {
	case <-time.After(time.Duration(min(1<<min(n-1, 5), 30)) * time.Second): // 1, 2, 4… the radio is silent meanwhile
	case <-e.quit:
		return
	}
	e.pmu.Lock()
	defer e.pmu.Unlock()
	if e.want && e.cmd == nil {
		if err := e.spawn(); err != nil {
			slog.Error("restart failed", "station", e.id, "err", err)
		} else {
			go e.safely(func() { e.shiftTrouble(TroubleEngine, "", false) })
		}
	}
}

func (e *Engine) StopProc() {
	defer caught("engine")
	e.pmu.Lock()
	e.want = false
	cmd, done := e.cmd, e.exited
	e.restarts, e.lastErr = 0, ""
	e.pmu.Unlock()
	e.cutLive()
	if c := e.away.Load(); c != nil && !e.leaving() {
		c.Surrender()
	}
	e.napping.Lock()
	slept := e.nap.Swap(nil)
	e.napping.Unlock()
	if slept != nil {
		e.resting((*stream.Mount).Rise)
		e.closeSong()
		e.announce("station_offline")
	}
	if cmd != nil {
		e.end(cmd, done)
	}
}

// end stops the process and waits for it.
func (e *Engine) end(cmd *exec.Cmd, done chan struct{}) {
	if m := e.master(); m != nil {
		m.Stopped()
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
	e.again.Store(true) // see comes
	defer e.again.Store(false)
	e.StopProc()
	for range 50 { // waits until wait() has finished recording the stop
		if !e.Running() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return e.Start()
}

// leaving tells whether the whole program is stopping, and not only this station.
func (e *Engine) leaving() bool { return e.app.ctx.Err() != nil }

// shutdown ends a station that is being deleted, or that comes back when OpenRegia starts again.
func (e *Engine) shutdown(back bool) {
	e.once.Do(func() { close(e.quit) })
	if c := e.Channel(); c != nil {
		c.Close()
	}
	e.stopVideo(back)
	select { // the record of what goes on air ends first
	case <-e.looped:
	case <-time.After(5 * time.Second):
	}
	e.StopProc()
}

func (e *Engine) announce(trigger string) {
	wait, done := e.app.order.take("station " + utoa(e.id))
	go func() {
		defer done()
		<-wait
		e.app.Bus.Publish(e.id, "status", e.Status(), false)
		e.publish()
		e.app.Fire(e.id, trigger, nil)
		e.tellTeam(trigger)
	}()
}

func (e *Engine) logf(f string, a ...any) {
	if e.logw != nil {
		fmt.Fprintf(e.logw, time.Now().Format("2006/01/02 15:04:05")+" [openregia:3] "+f+"\n", a...)
	}
}

func (e *Engine) command(c string) (string, error) {
	if n := e.nap.Load(); n != nil {
		return n.command(c)
	}
	return liq.Command(e.socket(), c)
}

// writeEmergency saves a list of tracks that Liquidsoap can play on its own: in a special period those of the period, if it has any.
func (e *Engine) writeEmergency() {
	var ms []model.Media
	for _, on := range []string{"coalesce(p.season_on, p.is_enabled)", "p.is_enabled"} {
		if e.app.DB.Raw(`SELECT DISTINCT m.* FROM media m JOIN playlist_media pm ON pm.media_id = m.id JOIN playlists p ON p.id = pm.playlist_id
			WHERE p.station_id = ? AND `+on+` AND NOT p.is_jingle AND p.type = 'default' LIMIT 500`, e.id).Scan(&ms).Error != nil {
			return // the one from the last time is better than an empty one
		}
		if len(ms) > 0 {
			break
		}
	}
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
	if e.away.Load() != nil { // who watches is waiting
		e.safely(e.syncVideo)
	}
	for n := 0; ; n++ {
		select {
		case <-e.quit:
			e.stopAir()
			close(e.looped)
			return
		case <-t.C:
			if s := e.nap.Load(); s != nil {
				e.needed = time.Time{} // it counts again from when it wakes up
				e.safely(s.goOn)
				e.safely(e.tick)
				e.safely(e.poll)
				if len(e.keepsAwake()) > 0 || e.Current().Broadcast.SleepMinutes == 0 {
					go e.Arouse(e.app.ctx, true)
				}
			} else if e.Running() {
				if h := e.hls.Load(); h != nil {
					h.StayAwake()
				}
				e.safely(e.tick)
				e.safely(e.tellEars)
				e.safely(e.share)
				e.safely(e.poll)
				if n%5 == 0 {
					e.safely(e.mayDoze)
				}
			}
			if n%3 == 0 {
				e.safely(e.syncVideo)
			}
			e.safely(e.tendAir)
			e.safely(e.tellAir)
			if n%600 == 599 && e.on.Load() {
				e.writeEmergency()
				go e.safely(e.lookAhead)
			}
		}
	}
}
