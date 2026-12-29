// Package core contiene la logica di OpenRegia: stazioni, messa in onda, media, integrazioni.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/stream"
)

var Version = "1.0.1"

type Config struct {
	DatabaseURL    string
	DataDir        string
	WebDir         string
	HTTPAddr       string
	HTTPSAddr      string
	StreamAddr     string
	ShoutAddr      string
	SFTPAddr       string
	InternalAddr   string
	PublicStream   string // porta pubblica per DJ e lettori
	PublicShout    string
	PublicSFTP     string
	CertDir        string // certificati HTTPS: li legge anche nginx
	ACMEDirectory  string // chi rilascia i certificati; vuoto = Let's Encrypt
	Domain         string // dominio scelto durante l'installazione
	Proxy          string // nome dell'nginx installato insieme al gestionale
	SetupCode      string // serve per creare il primo amministratore
	HarborBase     int
	DisableEngines bool
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func LoadConfig() Config {
	data := env("DATA_DIR", "/var/openregia")
	return Config{
		DatabaseURL: env("DATABASE_URL", "postgres://openregia:openregia@db:5432/openregia?sslmode=disable"),
		DataDir:     data, WebDir: env("WEB_DIR", "/app/web"),
		HTTPAddr: env("HTTP_ADDR", ":8080"), HTTPSAddr: env("HTTPS_ADDR", ":8443"),
		StreamAddr: env("STREAM_ADDR", ":8000"), ShoutAddr: env("SHOUTCAST_ADDR", ":8001"), SFTPAddr: env("SFTP_ADDR", ":2022"),
		InternalAddr: "127.0.0.1:6010",
		PublicStream: env("PUBLIC_STREAM_PORT", "8000"), PublicShout: env("PUBLIC_SHOUTCAST_PORT", "8001"), PublicSFTP: env("PUBLIC_SFTP_PORT", "2022"),
		CertDir: env("CERT_DIR", filepath.Join(data, "keys")), ACMEDirectory: os.Getenv("ACME_DIRECTORY"), Domain: strings.ToLower(strings.TrimSpace(os.Getenv("DOMAIN"))),
		Proxy: os.Getenv("TRUSTED_PROXY"), SetupCode: strings.TrimSpace(os.Getenv("SETUP_CODE")),
		HarborBase: 10000,
	}
}

type App struct {
	Cfg   Config
	DB    *gorm.DB
	Store *storage.Manager
	Hub   *stream.Hub
	Bus   *Bus
	Geo   *Geo
	Jobs  *Jobs
	HTTP  *http.Client

	settings atomic.Pointer[Settings]
	emu      sync.RWMutex
	engines  map[uint]*Engine
	relays   relayStats
	https    httpsState
	proxy    frontProxy
	Started  time.Time
	ctx      context.Context
	stop     context.CancelFunc
}

func (a *App) Path(parts ...string) string {
	return filepath.Join(append([]string{a.Cfg.DataDir}, parts...)...)
}

func OpenDB(url string) (*gorm.DB, error) {
	// ParameterizedQueries: nei log finisce la query, mai i valori (password, chiavi, indirizzi IP).
	lg := logger.New(slogWriter{}, logger.Config{SlowThreshold: 2 * time.Second, LogLevel: logger.Warn, IgnoreRecordNotFoundError: true, ParameterizedQueries: true})
	var db *gorm.DB
	var err error
	for i := 0; i < 40; i++ { // il database può metterci un po' ad avviarsi
		if db, err = gorm.Open(postgres.Open(url), &gorm.Config{Logger: lg, TranslateError: true}); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		return nil, fmt.Errorf("database non raggiungibile: %w", err)
	}
	if s, err := db.DB(); err == nil {
		s.SetMaxOpenConns(40)
		s.SetMaxIdleConns(10)
		s.SetConnMaxLifetime(30 * time.Minute)
	}
	return db, nil
}

type slogWriter struct{}

func (slogWriter) Printf(f string, v ...any) { slog.Warn("db", "msg", fmt.Sprintf(f, v...)) }

func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(model.All()...); err != nil {
		return err
	}
	for _, q := range []string{
		`CREATE INDEX IF NOT EXISTS idx_listeners_span ON listeners USING gist (` + ListenSpan("listeners") + `)`,
		`CREATE INDEX IF NOT EXISTS idx_hist_todo ON song_histories (id) WHERE listen_seconds IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_listeners_open ON listeners (station_id) WHERE ended_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_media_search ON media USING gin (to_tsvector('simple', coalesce(title,'')||' '||coalesce(artist,'')||' '||coalesce(album,'')))`,
		`CREATE INDEX IF NOT EXISTS idx_requests_open ON song_requests (station_id) WHERE played_at IS NULL`,
	} {
		if err := db.Exec(q).Error; err != nil {
			return err
		}
	}
	return nil
}

func New(cfg Config) (*App, error) {
	for _, d := range []string{"stations", "art/media", "art/station", "art/podcast", "art/episode", "art/streamer", "waveforms", "cache", "tmp", "uploads", "media", "recordings", "podcasts", "backups", "geo", "keys", "branding"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, d), 0o755); err != nil {
			return nil, fmt.Errorf("cartella dati non scrivibile: %w", err)
		}
	}
	db, err := OpenDB(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err := Migrate(db); err != nil {
		return nil, fmt.Errorf("aggiornamento del database: %w", err)
	}
	a := &App{Cfg: cfg, DB: db, Store: storage.NewManager(filepath.Join(cfg.DataDir, "cache")), Hub: stream.NewHub(), Bus: NewBus(),
		engines: map[uint]*Engine{}, Started: time.Now(), HTTP: &http.Client{Timeout: 20 * time.Second}}
	a.ctx, a.stop = context.WithCancel(context.Background())
	a.Geo = NewGeo(a.Path("geo"))
	a.Jobs = newJobs(a)
	a.relays.m = map[uint]relayStat{}
	if err := a.loadSettings(); err != nil {
		return nil, err
	}
	if d := cfg.Domain; d != "" && a.Settings().HTTPSDomain == "" { // scelto durante l'installazione
		if err := a.UpdateSettings(func(s *Settings) { s.HTTPSDomain, s.ForceHTTPS = d, true }); err != nil {
			return nil, err
		}
	}
	a.initHTTPS()
	if err := a.seed(); err != nil {
		return nil, err
	}
	a.hookListeners()
	return a, nil
}

// seed crea il ruolo di amministratore e chiude quello che un arresto improvviso ha lasciato aperto.
func (a *App) seed() error {
	var n int64
	a.DB.Model(&model.Role{}).Where("is_super").Count(&n)
	if n == 0 {
		if err := a.DB.Create(&model.Role{Name: "Amministratore", IsSuper: true, Global: []string{}}).Error; err != nil {
			return err
		}
	}
	a.DB.Model(&model.StorageLocation{}).Where("type = ?", model.StoreBackup).Count(&n)
	if n == 0 {
		a.DB.Create(&model.StorageLocation{Type: model.StoreBackup, Name: "Backup locali", Adapter: "local", Path: a.Path("backups")})
	}
	now := time.Now()
	a.DB.Model(&model.Listener{}).Where("ended_at IS NULL").Update("ended_at", now)
	a.DB.Model(&model.LiveSession{}).Where("ended_at IS NULL").Update("ended_at", now)
	a.DB.Model(&model.SongHistory{}).Where("ended_at IS NULL").Update("ended_at", now)
	a.DB.Model(&model.QueueItem{}).Where("sent").Updates(map[string]any{"sent": false})
	os.RemoveAll(a.Path("tmp"))
	return os.MkdirAll(a.Path("tmp"), 0o755)
}

func (a *App) Start() {
	var ids []uint
	a.DB.Model(&model.Station{}).Pluck("id", &ids)
	for _, id := range ids {
		a.Engine(id)
	}
	a.Jobs.Start()
	go a.runScheduler()
	go a.keepCertificate()
}

func (a *App) Stop() {
	a.stop()
	a.emu.RLock()
	var wg sync.WaitGroup
	for _, e := range a.engines {
		wg.Add(1)
		go func() { defer wg.Done(); e.shutdown() }()
	}
	a.emu.RUnlock()
	wg.Wait()
	now := time.Now()
	a.DB.Model(&model.Listener{}).Where("ended_at IS NULL").Update("ended_at", now)
}

// Engine restituisce il motore della stazione, creandolo se serve.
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
		e.shutdown()
	}
	a.Hub.Sync(id, nil)
}

// ---------------------------------------------------------------- impostazioni

type Settings struct {
	SetupDone      bool   `json:"setup_done"`
	InstanceName   string `json:"instance_name"`
	BaseURL        string `json:"base_url"`
	Locale         string `json:"locale"`
	PublicHome     bool   `json:"public_home"` // la pagina iniziale mostra l'elenco delle stazioni
	TrustProxy     bool   `json:"trust_proxy"`
	HTTPSDomain    string `json:"https_domain"`
	ForceHTTPS     bool   `json:"force_https"`
	AnalyticsLevel string `json:"analytics_level"` // full, anonymous, none
	HistoryDays    int    `json:"history_days"`    // 0 = per sempre
	ListenerDays   int    `json:"listener_days"`
	SyncMinutes    int    `json:"sync_minutes"`
	GeoAuto        bool   `json:"geo_auto"`
	CustomCSS      string `json:"custom_css"`

	SMTPHost     string `json:"smtp_host"`
	SMTPPort     int    `json:"smtp_port"`
	SMTPSecure   bool   `json:"smtp_secure"`
	SMTPUser     string `json:"smtp_user"`
	SMTPPassword string `json:"smtp_password,omitempty"`
	SMTPFrom     string `json:"smtp_from"`
	SMTPFromName string `json:"smtp_from_name"`

	BackupEnabled   bool       `json:"backup_enabled"`
	BackupTime      int        `json:"backup_time"` // HHMM
	BackupMedia     bool       `json:"backup_media"`
	BackupKeep      int        `json:"backup_keep"`
	BackupStorageID uint       `json:"backup_storage_id"`
	BackupLast      *time.Time `json:"backup_last"`
	BackupLastError string     `json:"backup_last_error"`

	Secret string `json:"secret,omitempty"` // sale per gli hash degli IP
}

func defaultSettings() *Settings {
	return &Settings{InstanceName: "OpenRegia", Locale: "it", PublicHome: true, AnalyticsLevel: "full", HistoryDays: 730, ListenerDays: 365, SyncMinutes: 5,
		SMTPPort: 587, BackupEnabled: true, BackupTime: 330, BackupKeep: 7, Secret: Token(24)}
}

func (a *App) Settings() *Settings { return a.settings.Load() }

func (a *App) loadSettings() error {
	s := defaultSettings()
	var row model.SettingRow
	err := a.DB.First(&row, "key = ?", "settings").Error
	if err == nil {
		if err := json.Unmarshal(row.Value, s); err != nil {
			return err
		}
		a.settings.Store(s)
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return a.SaveSettings(s)
}

func (a *App) SaveSettings(s *Settings) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := a.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&model.SettingRow{Key: "settings", Value: b}).Error; err != nil {
		return err
	}
	a.settings.Store(s)
	return nil
}

func (a *App) UpdateSettings(fn func(*Settings)) error {
	s := *a.Settings()
	fn(&s)
	return a.SaveSettings(&s)
}

// URL costruisce un indirizzo pubblico assoluto.
func (a *App) URL(p string) string { return strings.TrimRight(a.Settings().BaseURL, "/") + p }

// ---------------------------------------------------------------- registro attività

func (a *App) Audit(user *model.User, op, class, id, target string, station uint, changes map[string]any) {
	l := &model.AuditLog{Operation: op, Class: class, TargetID: id, Target: target, StationID: station, Changes: changes}
	if user != nil {
		l.UserID, l.UserName = user.ID, user.Name
		if l.UserName == "" {
			l.UserName = user.Email
		}
	}
	a.DB.Create(l)
}

// Attach apre database e archivi senza avviare la radio: serve ai comandi da terminale,
// che possono girare mentre il gestionale è acceso.
func Attach(cfg Config) (*App, error) {
	db, err := OpenDB(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	a := &App{Cfg: cfg, DB: db, Store: storage.NewManager(filepath.Join(cfg.DataDir, "cache")), Hub: stream.NewHub(), Bus: NewBus(), engines: map[uint]*Engine{}, Started: time.Now(), HTTP: &http.Client{Timeout: 20 * time.Second}}
	a.ctx, a.stop = context.WithCancel(context.Background())
	return a, a.loadSettings()
}
