// Package core holds the logic of OpenRegia: stations, broadcast, media, integrations.
package core

import (
	"cmp"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"openregia/internal/carry"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/rtc"
	"openregia/internal/storage"
	"openregia/internal/stream"
)

var Version = "1.20.1"

type Config struct {
	DatabaseURL    string
	DataDir        string
	WebDir         string
	LocalesDir     string
	HTTPAddr       string
	HTTPSAddr      string
	StreamAddr     string
	ShoutAddr      string
	SFTPAddr       string
	InternalAddr   string
	PublicStream   string // public port for DJs and players
	PublicShout    string
	PublicSFTP     string
	PublicHTTP3    string
	KeyDir         string // the key of the secrets: never in the database, never in a backup
	CertDir        string // HTTPS certificates: nginx reads them too
	ACMEDirectory  string // who issues the certificates; empty = Let's Encrypt
	Domain         string // domain chosen during the installation
	Proxy          string // name of the nginx installed together with OpenRegia
	CrowdAddress   string // where the pretend listeners come in, when it is not one of our own doors: see crowd.go
	SetupCode      string // needed to create the first administrator
	HarborBase     int
	SRTAddr        string // inside this computer
	PublicIP       string // where browsers find this server, when it cannot tell by itself
	DisableEngines bool
	Small          bool   // a server with little memory: see small.go
	CloudflareAPI  string // only for the tests
	AlexaCerts     string // the same: where the certificates of Amazon are, with root.pem next to them
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// envInt is for the ports inside this computer: only the fire drill changes them, to keep away from those of the radio.
func envInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return n
	}
	return def
}

func LoadConfig() Config {
	data := env("DATA_DIR", "/var/openregia")
	return Config{
		DatabaseURL: env("DATABASE_URL", "postgres://openregia:openregia@db:5432/openregia?sslmode=disable"),
		DataDir:     data, WebDir: env("WEB_DIR", "/app/web"), LocalesDir: env("LOCALES_DIR", "/app/locales"),
		HTTPAddr: env("HTTP_ADDR", ":8080"), HTTPSAddr: env("HTTPS_ADDR", ":8443"),
		StreamAddr: env("STREAM_ADDR", ":8000"), ShoutAddr: env("SHOUTCAST_ADDR", ":8001"), SFTPAddr: env("SFTP_ADDR", ":2022"),
		InternalAddr: env("INTERNAL_ADDR", "127.0.0.1:6010"), SRTAddr: env("SRT_ADDR", "127.0.0.1:6011"), PublicIP: strings.TrimSpace(os.Getenv("PUBLIC_IP")),
		PublicStream: env("PUBLIC_STREAM_PORT", "8000"), PublicShout: env("PUBLIC_SHOUTCAST_PORT", "8001"), PublicSFTP: env("PUBLIC_SFTP_PORT", "2022"), PublicHTTP3: port(env("PUBLIC_HTTP3_PORT", "443")),
		KeyDir:  env("KEY_DIR", filepath.Join(data, "secret")),
		CertDir: env("CERT_DIR", filepath.Join(data, "keys")), ACMEDirectory: os.Getenv("ACME_DIRECTORY"), CloudflareAPI: os.Getenv("CLOUDFLARE_API"), AlexaCerts: os.Getenv("ALEXA_CERTS"), Domain: strings.ToLower(strings.TrimSpace(os.Getenv("DOMAIN"))),
		Proxy: os.Getenv("TRUSTED_PROXY"), CrowdAddress: os.Getenv("CROWD_ADDRESS"), SetupCode: strings.TrimSpace(os.Getenv("SETUP_CODE")),
		Small:      Small(),
		HarborBase: envInt("HARBOR_BASE", 10000),
	}
}

type App struct {
	*appState
	DB *gorm.DB // see With
}

// appState is all the rest, the same for everybody.
type appState struct {
	Cfg   Config
	Store *storage.Manager
	Keys  *keyring // seals the secrets in the database
	gap   *outage  // what happens while the database is away

	standby atomic.Pointer[Standby] // nil on a main server
	Hub     *stream.Hub
	lounges lounges // of who listens together
	h3      http3
	Bus     *Bus
	Geo     *Geo
	Jobs    *Jobs
	Phones  Phones
	HTTP    *http.Client
	RTC     *rtc.Server // nil when its port could not be opened

	settings atomic.Pointer[Settings]
	writing  sync.Mutex // the settings, one change at a time
	emu      sync.RWMutex
	engines  map[uint]*Engine
	relays   relayStats
	load     serverLoad
	tryouts  tryouts
	channels atomic.Int32 // the test channels that play
	https    httpsState
	vitals   vitals
	days     sync.RWMutex // see days.go: held for reading while a day is put together
	care     dbCare
	one      chan struct{} // see heavy
	long     sync.Mutex    // see inLine
	gpu      gpu
	proxy    frontProxy
	bots     bots
	upd      updates
	speech   speech
	viewers  viewers
	alexa    alexa
	push     pushKey
	devices  deviceDesk
	shops    shopDesk
	found    sync.Mutex // one logo is drawn at a time
	status   statusDesk
	remindAt atomic.Int64 // when the next reminder of an event leaves
	telegram telegram
	letters  kept[[]model.BulletinPlan] // who writes one every week
	monthly  kept[[]model.MonthPost]    // who receives the page of the month
	lookups  lookups
	posters  posters
	outgoing outgoing // the posts on YouTube, Telegram and Mastodon
	kick     kickKey
	clips    clips
	plays    plays // of the podcasts
	lowSeen  bool  // who wants to know about too few listeners has been looked at
	find     finder
	patient  *http.Client // for answers that take their time
	far      *http.Client // for the addresses people write in the settings

	converting sync.Mutex     // voice messages, one at a time
	measuring  sync.Mutex     // tempo and key, the same
	pace       atomic.Int64   // milliseconds the last track took
	counting   sync.Mutex     // the page of a month, the same
	posting    sync.Mutex     // and its copies for everybody
	hunts      map[uint]hunt  // searches for doubles, by storage
	huntMore   map[uint]bool  // somebody asked again while a search was on
	rays       map[uint]*ray  // X-rays of the files, the same
	seeking    map[uint]*seek // and searches for the missing details
	cleaning   cleaning
	tapes      tapes
	opened     archiveWork
	entries    entries // who comes in for a time
	two        twoDesk
	syncing    sync.Mutex // the playlists with rules, one round at a time
	smartSoon  struct {   // the playlists with rules, a moment after the music has changed
		mu sync.Mutex
		t  *time.Timer
	}
	headlines  headlines
	coming     arrivals // playlists and points of another program, waiting for a yes
	eyes       eyes
	autos      automations
	homes      homes
	farOff     *http.Client // the same, for streams that never end
	weathers   weathers
	lyrics     lyricsDesk
	moments    Moments
	hooks      hookTurns
	order      inOrder
	apart      apart
	crowd      pretenders
	trying     atomic.Pointer[TrialWork] // the trial of the backups
	drilling   atomic.Pointer[DrillWork] // the fire drill
	lines      lines
	quick      quick
	leaving    leaving
	airSending sync.Mutex // the files of what goes on air leave one at a time
	cutting    sync.Mutex
	cut        []cutFile   // with cutting held
	begun      atomic.Bool // the stations have been started: see comes
	known      atomic.Bool // every station has its engine
	spares     spares
	soon       atomic.Bool                 // an update is about to begin
	doors      atomic.Pointer[carry.Doors] // nil: listeners come in from our own ports only
	stored     map[string]*comeback        // what people are hearing since OpenRegia left
	Started    time.Time
	ctx        context.Context
	stop       context.CancelFunc
}

func (a *App) Path(parts ...string) string {
	return filepath.Join(append([]string{a.Cfg.DataDir}, parts...)...)
}

// OpenDB waits for the database. The keys come with it: without them the secrets could not be read.
func OpenDB(cfg Config) (*gorm.DB, *keyring, error) {
	db, keys, _, err := openDB(cfg)
	return db, keys, err
}

func openDB(cfg Config) (*gorm.DB, *keyring, *outage, error) {
	keys, err := openKeyring(cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	// ParameterizedQueries: the query ends up in the logs, never the values (passwords, keys, IP addresses).
	lg := logger.New(slogWriter{}, logger.Config{SlowThreshold: 2 * time.Second, LogLevel: logger.Warn, IgnoreRecordNotFoundError: true, ParameterizedQueries: true})
	at, err := pgxConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, nil, nil, err
	}
	gap := newOutage(at)
	// Our questions are many and short: preparing machine code for the longer ones takes more than answering them. And on the
	// disks of today jumping from one point to another costs like reading in a row, so the indexes are worth using. With
	// more room than the 4 MB it has by itself, the database reads a month of a large radio through them, and not all the years.
	room := "16MB"
	if cfg.Small {
		room = "4MB"
	}
	ours := stdlib.OptionAfterConnect(func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `SET jit = off; SET random_page_cost = 1.1;
			SELECT set_config('work_mem', '`+room+`', false) WHERE pg_size_bytes(current_setting('work_mem')) < pg_size_bytes('`+room+`')`)
		return err
	})
	var db *gorm.DB
	for range 200 { // the database may take a while to start. New connections every time: after a failure the old ones are closed for good
		if db, err = gorm.Open(postgres.New(postgres.Config{Conn: sql.OpenDB(door{stdlib.GetConnector(*at, ours), gap})}), &gorm.Config{Logger: lg, TranslateError: true}); err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return nil, nil, nil, fmt.Errorf("database not reachable: %w", err)
	}
	if err := tellChanges(db); err != nil {
		return nil, nil, nil, err
	}
	if s, err := db.DB(); err == nil {
		open, idle := 40, 10
		if cfg.Small { // each one is a process with some megabytes of its own
			open, idle = 20, 3
		}
		s.SetMaxOpenConns(open)
		s.SetMaxIdleConns(idle)
		s.SetConnMaxLifetime(30 * time.Minute)
	}
	return db, keys, gap, nil
}

func pgxConfig(address string) (*pgx.ConnConfig, error) {
	at, err := pgx.ParseConfig(address)
	if err != nil {
		return nil, fmt.Errorf("the address of the database is wrong: %w", err)
	}
	// When the whole computer turns off the database may leave first, and looking for a name that is not there takes eight seconds.
	at.LookupFunc = func(ctx context.Context, host string) ([]string, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return net.DefaultResolver.LookupHost(ctx, host)
	}
	at.ConnectTimeout = cmp.Or(at.ConnectTimeout, 5*time.Second)
	return at, nil
}

type slogWriter struct{}

func (slogWriter) Printf(f string, v ...any) {
	for _, x := range v {
		if err, ok := x.(error); ok && (errors.Is(err, context.Canceled) || errors.Is(err, errAway)) {
			return // somebody closed the page before its answer: nothing went wrong. Or the database is away, and that has been said
		}
	}
	slog.Warn("db", "msg", fmt.Sprintf(f, v...))
}

// memoryWithTapes: up to 1.19 the memory had no old tapes, and two of their pieces would be the same thing to its index. The new one
// keeps the name: that version looks for it when somebody goes back, and with another name it would make its own again, and not start.
func memoryWithTapes(db *gorm.DB) error {
	if m := db.Migrator(); !m.HasTable("memory_entries") || m.HasColumn("memory_entries", "piece_id") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, q := range []string{
			`ALTER TABLE memory_entries ADD COLUMN piece_id bigint NOT NULL DEFAULT 0`,
			`DROP INDEX IF EXISTS idx_memory`,
			`CREATE UNIQUE INDEX idx_memory ON memory_entries (station_id, session_id, episode_id, piece_id)`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func Migrate(db *gorm.DB) error {
	// Up to 1.1.0 the demo station let listeners play single tracks: that is now something to turn on.
	replays := db.Migrator().HasTable("podcasts") && !db.Migrator().HasColumn("podcasts", "allow_download")
	// Up to 1.12 an episode did not say which recording it was made from.
	sources := db.Migrator().HasTable("episodes") && !db.Migrator().HasColumn("episodes", "recording_id")
	if want := shape(); !shaped(db, want) {
		if err := memoryWithTapes(db); err != nil {
			return err
		}
		if err := db.AutoMigrate(model.All()...); err != nil {
			return err
		}
		if err := putRow(db, shapeRow, want); err != nil {
			return err
		}
	}
	if replays {
		db.Exec("UPDATE stations SET enable_on_demand = false, enable_on_demand_download = false WHERE short_name = 'demo'")
	}
	if sources { // the length tells whether its sound is still that one, and with or without the pieces taken out
		db.Exec(`UPDATE episodes e SET recording_id = l.id, cuts = CASE WHEN abs(e.length - l.edited_length) < 1 THEN l.cuts END FROM live_sessions l
			WHERE l.episode_id = e.id AND e.media_path <> '' AND (abs(e.length - l.edited_length) < 1 OR abs(e.length - extract(epoch FROM l.ended_at - l.started_at)) < 60)`)
	}
	for _, q := range []string{
		// Up to 1.11.13 an episode made from a track stayed published after the track had been deleted.
		`UPDATE episodes SET media_id = NULL, media_name = '', size = 0, length = 0 WHERE media_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM media WHERE media.id = episodes.media_id)`,
		`CREATE INDEX IF NOT EXISTS idx_listeners_span ON listeners USING gist (` + ListenSpan("listeners") + `)`,
		`CREATE INDEX IF NOT EXISTS idx_hist_todo ON song_histories (id) WHERE listen_seconds IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_listeners_open ON listeners (station_id) WHERE ended_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_hist_open ON song_histories (station_id) WHERE ended_at IS NULL`,
		`DROP INDEX IF EXISTS idx_media_search`, // up to 1.8.1: no search ever used it
		`CREATE INDEX IF NOT EXISTS idx_requests_open ON song_requests (station_id) WHERE played_at IS NULL`,
		// Up to version 1.0 the delay was fixed: 5 seconds for listeners and 4 for DJs.
		`UPDATE stations SET broadcast = broadcast || jsonb_build_object('listen_buffer', 2, 'dj_buffer', CASE WHEN broadcast->>'dj_buffer' = '4' THEN 1 ELSE coalesce((broadcast->>'dj_buffer')::float, 1) END)
			WHERE broadcast->'listen_buffer' IS NULL`,
		// Up to 1.4 a live on Telegram could be 1080p, or vertical: Telegram shows them all at 1280x720.
		`UPDATE live_videos SET shape = 'horizontal', quality = CASE WHEN quality IN ('1080', '1440') THEN '720' ELSE quality END WHERE platform = 'telegram'`,
		// Version 1.0 stored these names already translated. Its role says whether this was one: looking through years of listeners
		// at every start took too long.
		`UPDATE listeners SET client = CASE client WHEN 'Sconosciuto' THEN '' ELSE client END, os = CASE os WHEN 'Sconosciuto' THEN '' ELSE os END WHERE 'Sconosciuto' IN (client, os)
			AND EXISTS (SELECT 1 FROM roles WHERE is_super AND name NOT LIKE 'i18n:%')`,
		`UPDATE roles SET name = 'i18n:["Administrator"]' WHERE is_super AND name NOT LIKE 'i18n:%'`,
	} {
		if err := db.Exec(q).Error; err != nil {
			return err
		}
	}
	return keepChanges(db)
}

func New(cfg Config) (*App, error) {
	i18n.Load(cfg.LocalesDir)
	for _, d := range []string{"stations", "art/media", "art/proposed", "art/station", "art/podcast", "art/episode", "art/streamer", "waveforms", "prints", "cache", "tmp", "uploads", "media", "recordings", "podcasts", "backups", "geo", "keys", "branding"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, d), 0o755); err != nil {
			return nil, fmt.Errorf("data folder not writable: %w", err)
		}
	}
	db, keys, gap, err := openDB(cfg)
	if err != nil {
		return nil, err
	}
	if err := Migrate(db); err != nil {
		return nil, fmt.Errorf("database upgrade: %w", err)
	}
	a := &App{DB: db, appState: &appState{Cfg: cfg, Keys: keys, gap: gap, Store: storage.NewManager(filepath.Join(cfg.DataDir, "cache")), Hub: stream.NewHub(), Bus: NewBus(),
		engines: map[uint]*Engine{}, Started: time.Now(), HTTP: &http.Client{Timeout: 20 * time.Second}, patient: &http.Client{}}}
	a.far, a.farOff = a.outside(20*time.Second), a.outside(0)
	a.ctx, a.stop = context.WithCancel(context.Background())
	gap.watch(a.ctx, db, a.caughtUp)
	if err := a.fillArtists(); err != nil {
		return nil, fmt.Errorf("database upgrade: %w", err)
	}
	a.Geo = NewGeo(a.Path("geo"))
	a.one = make(chan struct{}, 1)
	a.entries.wake = make(chan struct{}, 1)
	a.Jobs = newJobs(a)
	a.find.program.Dir = a.Path("find")
	a.relays.m = map[uint]relayStat{}
	a.moments.again = make(chan struct{})
	a.quick.open(quickRoot, cfg.DataDir)
	if err := a.openKeys(); err != nil {
		return nil, fmt.Errorf("keys: %w", err)
	}
	if err := a.loadSettings(); err != nil {
		return nil, err
	}
	if d := cfg.Domain; d != "" && a.Settings().HTTPSDomain == "" { // chosen during the installation
		if err := a.UpdateSettings(func(s *Settings) error { s.HTTPSDomain, s.ForceHTTPS = d, true; return nil }); err != nil {
			return nil, err
		}
	}
	if a.Cfg.SetupCode == "off" {
		a.Cfg.SetupCode = ""
	} else if a.Cfg.SetupCode == "" && !a.Settings().SetupDone { // installed by hand: whoever gets here first must not become its administrator
		a.Cfg.SetupCode = strings.ToLower(HashToken(Token(16)))[:16]
		slog.Warn("OpenRegia has no administrator yet: this code is needed to create one", "setup_code", a.Cfg.SetupCode)
	}
	a.initHTTPS()
	a.loadStandby()
	a.startBots()
	a.takeStock()
	if err := a.seed(); err != nil {
		return nil, err
	}
	a.hookListeners()
	return a, nil
}

// seed creates the administrator role and closes whatever a sudden stop left open.
func (a *App) seed() error {
	var n int64
	a.DB.Model(&model.Role{}).Where("is_super").Count(&n)
	if n == 0 {
		if err := a.DB.Create(&model.Role{Name: i18n.Note("administrator"), IsSuper: true, Global: []string{}}).Error; err != nil {
			return err
		}
	}
	a.DB.Model(&model.StorageLocation{}).Where("type = ?", model.StoreBackup).Count(&n)
	if n == 0 {
		a.DB.Create(&model.StorageLocation{Type: model.StoreBackup, Name: i18n.Note("local_backups"), Adapter: "local", Path: a.Path("backups")})
	}
	a.closeOpen()
	os.Remove(a.Path("restore.sql")) // before 1.11.7 a restore that was stopped halfway left it here
	a.emptyTmp()
	return os.MkdirAll(a.Path("tmp"), 0o755)
}

// closeOpen ends what a sudden stop, or a copy of the main server, left open.
func (a *App) closeOpen() {
	end := time.Now()
	// After a power cut the computer may come back hours later, and nobody was listening in the meantime.
	var last sql.NullTime
	if err := a.DB.Model(&model.Vital{}).Select("max(moment)").Row().Scan(&last); err == nil && last.Valid { // a row is written when its five minutes are over: the server was on for another five, at most
		if at := last.Time.Add(2 * vitalBucket); at.Before(end) {
			end = at
		}
	}
	stations, songs := a.awayListeners() // after an update these are still there
	for _, m := range []any{&model.Listener{}, &model.LiveSession{}, &model.SongHistory{}} {
		q := a.DB.Model(m).Where("ended_at IS NULL")
		switch m.(type) {
		case *model.Listener:
			q = q.Where("station_id NOT IN ?", append(stations, 0))
		case *model.SongHistory:
			q = q.Where("id NOT IN ?", append(songs, 0))
		}
		q.Update("ended_at", gorm.Expr("GREATEST(started_at, ?)", end))
	}
	a.DB.Model(&model.QueueItem{}).Where("sent").Updates(map[string]any{"sent": false})
	// Before 1.9.1 requests joined the queue by themselves: these go back to wait for a yes.
	a.DB.Exec(`DELETE FROM queue_items q USING song_requests r WHERE q.request_id = r.id AND NOT r.accepted AND r.played_at IS NULL`)
}

func (a *App) Start() {
	var ids []uint
	a.DB.Model(&model.Station{}).Pluck("id", &ids)
	for _, id := range ids {
		a.Engine(id)
	}
	a.known.Store(true)
	if !a.Passive() {
		if err := a.SetDatabase(a.Settings().DatabaseCare || a.Cfg.Small); err != nil {
			slog.Warn("the settings of the database could not be changed", "err", err)
		}
	}
	a.callBack()
	go a.watchAir()
	go a.keepSpares()
	a.tidyTrial()
	a.Jobs.Start()
	go a.runFinder()
	go a.runHelper()
	carry.Hello()
	go a.runScheduler()
	go a.watchVitals()
	go a.keepCertificate()
	go a.runMoments()
	go a.TendPhones()
	go a.TendHomes()
	go a.watchDoors()
	a.EyesChanged()
	if s := a.standby.Load(); s != nil {
		go a.runStandby(s)
	}
}

func (a *App) Stop() {
	a.stop()
	a.statusLeaves()
	a.SavePlays()
	if d := a.doors.Load(); d != nil { // who comes in from now on waits for the next one
		d.Close()
	}
	kept := []uint{0}
	for _, e := range a.Engines() {
		if e.gone.Load() {
			kept = append(kept, e.id)
		}
	}
	var wg sync.WaitGroup
	wg.Go(a.TendPhones)
	wg.Go(a.TendHomes)
	for _, e := range a.Engines() {
		wg.Go(func() { e.shutdown(true) })
	}
	wg.Wait()
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second) // if the database is gone, closeOpen does it at the next start
	defer cancel()
	a.DB.WithContext(ctx).Model(&model.Listener{}).Where("ended_at IS NULL AND station_id NOT IN ?", kept).Update("ended_at", now)
}

// Engines are the stations of this server, in order.
func (a *App) Engines() []*Engine {
	a.emu.RLock()
	out := slices.Collect(maps.Values(a.engines))
	a.emu.RUnlock()
	slices.SortFunc(out, func(x, y *Engine) int { return cmp.Compare(x.id, y.id) })
	return out
}

// running are the ones whose sound is going out.
func (a *App) running() []*Engine {
	return slices.DeleteFunc(a.Engines(), func(e *Engine) bool { return !e.Running() })
}

// Engine returns the engine of a station, creating it if needed.
func (a *App) Engine(id uint) *Engine {
	a.emu.RLock()
	e := a.engines[id]
	a.emu.RUnlock()
	if e != nil {
		return e
	}
	a.emu.Lock()
	defer a.emu.Unlock()
	if e = a.engines[id]; e == nil {
		e = newEngine(a, id)
		a.engines[id] = e
		go e.loop()
	}
	return e
}

func (a *App) dropEngine(id uint) {
	a.emu.Lock()
	e := a.engines[id]
	delete(a.engines, id)
	a.emu.Unlock()
	if e != nil {
		e.shutdown(false)
		a.quick.free(e.dir())
		if k := e.past.Swap(nil); k != nil {
			k.past.Close(k.mount)
		}
	}
	a.Hub.Sync(id, nil)
}

// ---------------------------------------------------------------- settings

type Settings struct {
	SetupDone      bool   `json:"setup_done"`
	InstanceName   string `json:"instance_name"`
	BaseURL        string `json:"base_url"`
	Locale         string `json:"locale"`
	PublicHome     bool   `json:"public_home"`     // the home page shows the list of stations
	MainStationID  uint   `json:"main_station_id"` // 0 = none
	MainHome       bool   `json:"main_home"`       // the home page is the page of the main station
	TrustProxy     bool   `json:"trust_proxy"`
	HTTPSDomain    string `json:"https_domain"`
	SpareDomain    string `json:"spare_domain"` // it leads here too: for when the first one does not answer
	ForceHTTPS     bool   `json:"force_https"`
	HTTP3          bool   `json:"http3"`           // see http3.go
	VideoCard      bool   `json:"video_card"`      // the graphics card of this server makes the live videos: see card.go
	AnalyticsLevel string `json:"analytics_level"` // full, anonymous, none
	HistoryDays    int    `json:"history_days"`    // 0 = forever
	ListenerDays   int    `json:"listener_days"`
	SyncMinutes    int    `json:"sync_minutes"`
	BinDays        int    `json:"bin_days"`         // what was deleted can be put back for this long. 0: it is deleted at once
	UpdateCheck    bool   `json:"update_check"`     // asks GitHub once a day whether a new version is out
	DatabaseCare   bool   `json:"database_care"`    // OpenRegia looks after the database: see database.go
	AutoUpdate     string `json:"auto_update"`      // installs the new versions by itself: see night.go. Empty: never, fixes, all
	AutoUpdateFrom int    `json:"auto_update_from"` // the hours of the clock between which it may
	AutoUpdateTo   int    `json:"auto_update_to"`
	CacheGB        int    `json:"cache_gb"` // local copies of each remote storage
	GeoAuto        bool   `json:"geo_auto"`
	CustomCSS      string `json:"custom_css"`

	SMTPHost     string `json:"smtp_host"`
	SMTPPort     int    `json:"smtp_port"`
	SMTPSecure   bool   `json:"smtp_secure"`
	SMTPUser     string `json:"smtp_user"`
	SMTPPassword string `json:"smtp_password,omitempty"`
	SMTPFrom     string `json:"smtp_from"`
	SMTPFromName string `json:"smtp_from_name"`

	StunURL      string `json:"stun_url"` // for the guests of the live shows. Empty: DefaultStun; "none": no server
	TurnURL      string `json:"turn_url"`
	TurnUser     string `json:"turn_user"` // empty with a password: a secret shared with the server
	TurnPassword string `json:"turn_password,omitempty"`

	BackupEnabled   bool       `json:"backup_enabled"`
	BackupTime      int        `json:"backup_time"` // HHMM
	BackupMedia     bool       `json:"backup_media"`
	BackupKeep      int        `json:"backup_keep"`
	BackupStorageID uint       `json:"backup_storage_id"`
	BackupEncrypt   bool       `json:"backup_encrypt"` // the whole file, not only the secrets
	BackupLast      *time.Time `json:"backup_last"`
	// Every change leaves for the storage as it happens: see moments.go.
	BackupContinuous        bool   `json:"backup_continuous"`
	BackupContinuousStorage uint   `json:"backup_continuous_storage"` // 0: the first one for backups
	BackupContinuousDays    int    `json:"backup_continuous_days"`    // how far back one can go
	BackupContinuousID      string `json:"backup_continuous_id"`
	BackupLastError         string `json:"backup_last_error"`
	BackupTest              bool   `json:"backup_test"` // opens the last one, once a week: see trial.go

	Secret string `json:"secret,omitempty"` // salt for the IP hashes
}

// secrets are the ones that the database keeps sealed.
func (s *Settings) secrets() map[string]*string {
	return map[string]*string{"smtp_password": &s.SMTPPassword, "turn_password": &s.TurnPassword, "secret": &s.Secret}
}

// DefaultStun tells a browser what address it has on the internet: free, and no sound passes through it.
const DefaultStun = "stun:stun.cloudflare.com:3478"

// StunServer is the one that tells this server its address from outside. Empty when nobody must be asked.
func (a *App) StunServer() string {
	if u := strings.Fields(cmp.Or(a.Settings().StunURL, DefaultStun)); len(u) > 0 && u[0] != "none" {
		return u[0]
	}
	return ""
}

func defaultSettings() *Settings {
	return &Settings{InstanceName: "OpenRegia", Locale: "en", PublicHome: true, AnalyticsLevel: "full", UpdateCheck: true, AutoUpdateFrom: 2, AutoUpdateTo: 6, HistoryDays: 730, ListenerDays: 365, SyncMinutes: 5, BinDays: 7, CacheGB: 5,
		SMTPPort: 587, BackupEnabled: true, BackupTime: 330, BackupKeep: 7, BackupContinuousDays: 7, BackupTest: true, Secret: Token(24)}
}

// SetupCodeOK checks the code needed to use a server that has no administrator yet.
func (a *App) SetupCodeOK(code string) bool {
	k := a.Cfg.SetupCode
	return k == "" || subtle.ConstantTimeCompare([]byte(k), []byte(strings.TrimSpace(code))) == 1
}

// Context ends when the server shuts down.
func (a *App) Context() context.Context { return a.ctx }

func (a *App) Settings() *Settings { return a.settings.Load() }

func (a *App) loadSettings() error {
	s := defaultSettings()
	var row model.SettingRow
	err := a.DB.First(&row, "key = ?", "settings").Error
	if err == nil {
		if err := json.Unmarshal(row.Value, s); err != nil {
			return err
		}
		for name, v := range s.secrets() {
			if *v, err = a.Keys.Open("settings."+name, *v); err != nil {
				slog.Error("a secret does not open", "where", name, "err", err)
			}
		}
		a.useSettings(s)
		a.lookForLocked()
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	s.DatabaseCare = true // who comes from an earlier version turns it on by hand
	return a.saveSettings(s)
}

func (a *App) saveSettings(s *Settings) error {
	kept := *s
	for name, v := range kept.secrets() {
		*v = a.Keys.Seal("settings."+name, *v)
	}
	if err := putRow(a.DB, "settings", &kept); err != nil {
		return err
	}
	a.useSettings(s)
	return nil
}

func (a *App) useSettings(s *Settings) {
	storage.SetCacheLimit(int64(s.CacheGB) << 30)
	a.settings.Store(s)
	for _, e := range a.Engines() { // the addresses people are given may have changed
		e.SongsChanged()
	}
}

// UpdateSettings changes something and leaves the rest as it is, even when two changes come together. With an error
// nothing changes.
func (a *App) UpdateSettings(change func(*Settings) error) error {
	a.writing.Lock()
	defer a.writing.Unlock()
	s := *a.Settings()
	if err := change(&s); err != nil {
		return err
	}
	return a.saveSettings(&s)
}

// URL builds an absolute public address.
func (a *App) URL(p string) string { return strings.TrimRight(a.Settings().BaseURL, "/") + p }

// ---------------------------------------------------------------- activity log

// T translates a text into the language chosen for the installation.
func (a *App) T(text string, args ...any) string { return i18n.T(a.Settings().Locale, text, args...) }

func (a *App) Audit(user *model.User, op, class, id, target string, station uint, changes map[string]any) {
	if class != "" {
		class = i18n.Note(class)
	}
	l := &model.AuditLog{Operation: op, Class: class, TargetID: id, Target: target, StationID: station, Changes: changes}
	if user != nil {
		l.UserID, l.UserName = user.ID, user.Name
		if l.UserName == "" {
			l.UserName = user.Email
		}
	}
	if c := a.change(); c != nil {
		l.Change, l.Access = c.ID, c.Access
		c.said.Store(true)
	}
	a.DB.Create(l)
}

// Attach opens database and storage without starting the radio: it is for the command line,
// which can run while the server is on.
func Attach(cfg Config) (*App, error) {
	i18n.Load(cfg.LocalesDir)
	db, keys, err := OpenDB(cfg)
	if err != nil {
		return nil, err
	}
	a := &App{DB: db, appState: &appState{Cfg: cfg, Keys: keys, Store: storage.NewManager(filepath.Join(cfg.DataDir, "cache")), Hub: stream.NewHub(), Bus: NewBus(), engines: map[uint]*Engine{}, Started: time.Now(), HTTP: &http.Client{Timeout: 20 * time.Second}}}
	a.far, a.farOff = a.outside(20*time.Second), a.outside(0)
	a.ctx, a.stop = context.WithCancel(context.Background())
	return a, a.loadSettings()
}
