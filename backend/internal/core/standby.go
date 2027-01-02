package core

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/vault"
)

// A second OpenRegia server can stand by: it copies everything from the main one, watches it,
// and goes on air when the main one stops answering. The main server knows only the hash of the
// pairing key and the address of the other one. The standby server keeps its own settings in a
// file, because its database is replaced by the one of the main server at every copy.

// ---------------------------------------------------------------- on the main server

// StandbyPeer is what the main server knows about its standby server.
type StandbyPeer struct {
	KeyHash string     `json:"key_hash,omitempty"`
	Address string     `json:"address"` // where browsers and players find it
	Version string     `json:"version"`
	Seen    *time.Time `json:"seen"`
	Copied  *time.Time `json:"copied"`
}

const peerRow = "standby"

func (a *App) StandbyPeer() *StandbyPeer {
	p := &StandbyPeer{}
	var row model.SettingRow
	if a.DB.First(&row, "key = ?", peerRow).Error == nil {
		_ = json.Unmarshal(row.Value, p)
	}
	return p
}

func (a *App) saveStandbyPeer(p *StandbyPeer) error {
	b, _ := json.Marshal(p)
	return a.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&model.SettingRow{Key: peerRow, Value: b}).Error
}

// NewStandbyCode creates the code to paste on the other server. The previous one stops working.
func (a *App) NewStandbyCode(address string) (string, error) {
	k := Token(40)
	return strings.TrimRight(address, "/") + "#" + k, a.saveStandbyPeer(&StandbyPeer{KeyHash: HashToken(k)})
}

func (a *App) ForgetStandby() error {
	return a.DB.Delete(&model.SettingRow{}, "key = ?", peerRow).Error
}

// StandbyKey checks the key of the standby server.
func (a *App) StandbyKey(k string) bool {
	p := a.StandbyPeer()
	return a.standby.Load() == nil && p.KeyHash != "" && subtle.ConstantTimeCompare([]byte(p.KeyHash), []byte(HashToken(k))) == 1
}

// StandbyHello records that the standby server is there.
func (a *App) StandbyHello(address, version string, copied *time.Time) error {
	p, now := a.StandbyPeer(), time.Now()
	p.Address, p.Version, p.Seen, p.Copied = strings.TrimRight(address, "/"), version, &now, copied
	return a.saveStandbyPeer(p)
}

// StandbyAddress is the second address for players, if the standby server is ready to take over.
func (a *App) StandbyAddress() string {
	if a.standby.Load() != nil {
		return ""
	}
	p := a.StandbyPeer()
	if p.Seen == nil || p.Copied == nil || time.Since(*p.Seen) > 24*time.Hour {
		return ""
	}
	return p.Address
}

// Snapshot creates the archive for the standby server: database, images and keys.
func (a *App) Snapshot() (string, error) {
	_, f, err := a.archive(false, false) // its secrets are sealed: the key travels on its own
	return f, err
}

// HandKey closes the key of the secrets for the standby server, which must be able to go on air with them.
func (a *App) HandKey(pairing string) *vault.Box { return a.Keys.Current().Hand(pairing) }

// takeKey makes the key of the main server the one of this server too: the recovery code is then the same.
func (a *App) takeKey(ctx context.Context, s *StandbyConfig) error {
	res, err := askMain(ctx, s, "GET", "key", nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var b vault.Box
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&b); err != nil {
		return err
	}
	k, err := b.Take(s.Key)
	if err != nil {
		return err
	}
	if k.ID == a.Keys.Current().ID {
		return nil
	}
	return a.Keys.Use(k)
}

// InstanceID recognizes an installation without revealing anything about it.
func (a *App) InstanceID() string { return HashToken("instance " + a.Settings().Secret)[:16] }

// ---------------------------------------------------------------- on the standby server

type StandbyConfig struct {
	Main     string     `json:"main"`
	Key      string     `json:"key,omitempty"`
	MainID   string     `json:"main_id"`
	Address  string     `json:"address"`
	Wait     int        `json:"wait"`  // seconds without an answer before going on air
	Every    int        `json:"every"` // minutes between two copies
	Copied   *time.Time `json:"copied"`
	Error    string     `json:"error"`
	DNSToken string     `json:"dns_token,omitempty"` // Cloudflare
	DNSName  string     `json:"dns_name"`
	DNSIP    string     `json:"dns_ip"`  // address of this server; empty: found out by itself
	MainIP   string     `json:"main_ip"` // what the record contained before the switch
	DNSError string     `json:"dns_error"`
}

// StandbyState is what the control panel shows.
type StandbyState struct {
	StandbyConfig
	Answers bool      `json:"answers"`
	Since   time.Time `json:"since"` // since when it answers, or doesn't
	Active  bool      `json:"active"`
	Forced  bool      `json:"forced"` // put on air by a person: it does not go back by itself
	Copying bool      `json:"copying"`
	HasDNS  bool      `json:"has_dns"`
}

type Standby struct {
	mu   sync.Mutex
	s    StandbyState
	stop context.CancelFunc
}

func (a *App) standbyFile() string { return a.Path("standby.json") }

func (a *App) loadStandby() {
	b, err := os.ReadFile(a.standbyFile())
	if err != nil {
		return
	}
	s := &Standby{}
	if err := json.Unmarshal(b, &s.s.StandbyConfig); err != nil || s.s.Main == "" {
		slog.Error("the settings of the standby server can't be read", "err", err)
		return
	}
	s.s.Answers, s.s.Since = true, time.Now()
	a.standby.Store(s)
}

// StandbyState returns nil on a main server.
func (a *App) StandbyState() *StandbyState {
	s := a.standby.Load()
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.s
	x.HasDNS = x.DNSToken != ""
	return &x
}

// Passive tells whether this is a standby server that is waiting: it does not play and accepts no changes.
func (a *App) Passive() bool {
	s := a.StandbyState()
	return s != nil && !s.Active
}

// changeStandby updates the settings and writes them to disk.
func (a *App) changeStandby(fn func(*StandbyState)) {
	s := a.standby.Load()
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.s)
	b, _ := json.MarshalIndent(s.s.StandbyConfig, "", "  ")
	tmp := a.standbyFile() + ".tmp"
	err := os.WriteFile(tmp, b, 0o600)
	if err == nil {
		err = os.Rename(tmp, a.standbyFile())
	}
	if err != nil {
		slog.Error("the settings of the standby server can't be saved", "err", err)
	}
}

// SetStandby changes the choices of the administrator.
func (a *App) SetStandby(fn func(*StandbyConfig)) {
	a.changeStandby(func(s *StandbyState) {
		fn(&s.StandbyConfig)
		s.Wait, s.Every = min(max(s.Wait, 10), 600), min(max(s.Every, 5), 1440)
	})
}

// JoinMain turns this server into the standby of another one. Everything it contains is replaced.
func (a *App) JoinMain(code, address string) error {
	if a.standby.Load() != nil {
		return i18n.Err("this_is_already_a_standby_server")
	}
	main, key, ok := strings.Cut(strings.TrimSpace(code), "#")
	u, err := url.Parse(main)
	if !ok || err != nil || u.Host == "" || len(key) < 20 {
		return i18n.Err("the_code_isnt_right_copy")
	}
	s := &Standby{}
	s.s.StandbyConfig = StandbyConfig{Main: main, Key: key, Address: strings.TrimRight(address, "/"), Wait: 30, Every: 30}
	s.s.Answers, s.s.Since = true, time.Now()
	id, err := a.askStatus(a.ctx, &s.s.StandbyConfig)
	if err != nil {
		return i18n.Err("the_main_server_cant_be_reached", "error", Explain(err))
	}
	if id.Instance == a.InstanceID() {
		return i18n.Err("the_code_is_from_this_same")
	}
	s.s.MainID = id.Instance
	if err := a.hello(a.ctx, &s.s.StandbyConfig); err != nil {
		return err
	}
	a.standby.Store(s)
	a.changeStandby(func(*StandbyState) {})
	a.stopEngines()
	go a.runStandby(s)
	return nil
}

// Promote makes this server a main one: it stops watching the other and keeps what it has.
func (a *App) Promote() {
	airMu.Lock()
	defer airMu.Unlock()
	s := a.standby.Swap(nil)
	if s == nil {
		return
	}
	s.mu.Lock()
	active := s.s.Active
	if s.stop != nil {
		s.stop()
	}
	s.mu.Unlock()
	os.Remove(a.standbyFile())
	_ = a.ForgetStandby()
	if !active {
		a.closeOpen()
		a.autostart()
	}
}

type mainStatus struct {
	Instance string `json:"instance"`
	Version  string `json:"version"`
	Standby  bool   `json:"standby"`
}

var errNoAnswer = i18n.Err("the_server_doesnt_answer")

// askStatus asks the main server whether it is alive. Once the DNS record has been switched the
// name leads here, so the question goes straight to the old address. That connection carries no
// secrets, and the certificate may belong to a proxy: only the identity in the answer matters.
func (a *App) askStatus(ctx context.Context, s *StandbyConfig) (*mainStatus, error) {
	st, err := a.statusAt(ctx, s, s.Main)
	if rest, https := strings.CutPrefix(s.Main, "https://"); err != nil && https && s.MainIP != "" && ctx.Err() == nil {
		return a.statusAt(ctx, s, "http://"+rest) // Cloudflare can talk to the server without HTTPS
	}
	return st, err
}

func (a *App) statusAt(ctx context.Context, s *StandbyConfig, base string) (*mainStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	tr := &http.Transport{DisableKeepAlives: true}
	if s.MainIP != "" {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // see above
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, _ := net.SplitHostPort(addr)
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(s.MainIP, port))
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/status", nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	st := &mainStatus{}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(st) != nil || st.Instance == "" || st.Standby || s.MainID != "" && st.Instance != s.MainID {
		return nil, errNoAnswer
	}
	return st, nil
}

// mainClient has no overall limit: a copy can take a long time.
var mainClient = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 15 * time.Minute, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: 4}}

// notOnMain: the main server answers that there is no such thing.
type notOnMain struct{ error }

func (e notOnMain) Unwrap() error   { return e.error }
func (notOnMain) Is(err error) bool { return err == fs.ErrNotExist }

func askMain(ctx context.Context, s *StandbyConfig, method, path string, body any) (*http.Response, error) {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.Main+"/api/standby/"+path, in)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Standby-Key", s.Key)
	res, err := mainClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		var e struct{ Error string }
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e)
		if e.Error == "" {
			e.Error = res.Status
		}
		err := i18n.Err("the_main_server_refused_error", "error", e.Error)
		if res.StatusCode == http.StatusNotFound {
			err = notOnMain{err}
		}
		return nil, err
	}
	return res, nil
}

func (a *App) hello(ctx context.Context, s *StandbyConfig) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := askMain(ctx, s, "POST", "hello", map[string]any{"address": s.Address, "version": Version, "copied": s.Copied})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	st := mainStatus{}
	if json.NewDecoder(res.Body).Decode(&st) != nil || st.Version != Version {
		return i18n.Err("the_two_servers_must_have", "main", st.Version, "here", Version)
	}
	return nil
}

// runStandby copies and watches until the server is promoted or shut down.
func (a *App) runStandby(s *Standby) {
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	s.mu.Lock()
	s.stop = cancel
	s.mu.Unlock()
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	copies := make(chan struct{}, 1)
	var next, greet, dns time.Time
	for {
		st := a.StandbyState()
		if st == nil || ctx.Err() != nil {
			return
		}
		_, err := a.askStatus(ctx, &st.StandbyConfig)
		if ctx.Err() != nil {
			return
		}
		if (err == nil) != st.Answers {
			a.changeStandby(func(x *StandbyState) { x.Answers, x.Since = err == nil, time.Now() })
			st = a.StandbyState()
			slog.Info("main server", "answers", err == nil)
		}
		quiet := time.Since(st.Since)
		switch {
		case !st.Answers && !st.Active && st.Copied != nil && quiet > time.Duration(st.Wait)*time.Second:
			a.takeOver(false)
			dns = time.Time{}
		case st.Answers && st.Active && !st.Forced && quiet > time.Minute:
			a.giveBack(ctx)
			next = time.Now().Add(time.Minute)
		}
		if st = a.StandbyState(); st == nil {
			return
		}
		if st.Active && st.HasDNS && st.MainIP == "" && time.Since(dns) > 20*time.Second {
			dns = time.Now()
			a.switchDNS(ctx, true)
		}
		if st.Answers && !st.Active && st.MainIP != "" && time.Since(dns) > 20*time.Second { // restarted while it was on air
			dns = time.Now()
			a.switchDNS(ctx, false)
		}
		if st.Answers && !st.Active {
			if time.Since(greet) > 5*time.Minute {
				greet = time.Now()
				_ = a.hello(ctx, &st.StandbyConfig)
			}
			if time.Now().After(next) {
				next = time.Now().Add(time.Duration(st.Every) * time.Minute)
				select {
				case copies <- struct{}{}:
					go func() {
						defer caught("standby")
						defer func() { <-copies }()
						if a.CopyMain(ctx) != nil {
							time.Sleep(time.Minute)
						}
						greet = time.Time{}
					}()
				default:
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ---------------------------------------------------------------- copy

var copyMu sync.Mutex

// airMu keeps apart going on air and what only a server off the air may do.
var airMu sync.Mutex

// offAir does something during which this server cannot go on air, unless it is there already.
func (a *App) offAir(do func() error) error {
	airMu.Lock()
	defer airMu.Unlock()
	if !a.Passive() {
		return i18n.Err("while_this_server_is_on_air")
	}
	return do()
}

// CopyMain copies database, images and music from the main server.
func (a *App) CopyMain(ctx context.Context) error {
	if !copyMu.TryLock() {
		return i18n.Err("a_copy_is_already_under_way")
	}
	defer copyMu.Unlock()
	st := a.StandbyState()
	if st == nil || st.Active {
		return i18n.Err("while_this_server_is_on_air")
	}
	a.changeStandby(func(s *StandbyState) { s.Copying = true })
	err := a.copyMain(ctx, &st.StandbyConfig)
	a.changeStandby(func(s *StandbyState) {
		s.Copying, s.Error = false, ""
		if err != nil {
			s.Error = i18n.Pack(err)
		} else {
			now := time.Now()
			s.Copied = &now
		}
	})
	if err != nil {
		slog.Warn("copy from the main server failed", "err", err)
		return err
	}
	if st := a.StandbyState(); st != nil {
		_ = a.hello(ctx, &st.StandbyConfig)
	}
	return nil
}

func (a *App) copyMain(ctx context.Context, s *StandbyConfig) error {
	if err := a.hello(ctx, s); err != nil {
		return err
	}
	if err := a.takeKey(ctx, s); err != nil {
		return err
	}
	res, err := askMain(ctx, s, "GET", "snapshot", nil)
	if err != nil {
		return err
	}
	file := a.Path("tmp", Token(8)+".tar.gz")
	defer os.Remove(file)
	f, err := os.Create(file)
	if err == nil {
		_, err = io.Copy(f, res.Body)
		if e := f.Close(); err == nil {
			err = e
		}
	}
	res.Body.Close()
	if err != nil {
		return err
	}
	if err := a.offAir(func() error { return a.restoreLive(file) }); err != nil {
		return err
	}
	var ls []model.StorageLocation
	a.DB.Where("adapter = 'local' AND type <> ?", model.StoreBackup).Order("id").Find(&ls)
	for _, l := range ls {
		if rel, err := filepath.Rel(a.Cfg.DataDir, l.Path); err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		dst, err := a.Store.Build(&l)
		if err != nil {
			return err
		}
		src := &peerDriver{cfg: s, id: l.ID}
		_, from, to, err := a.copyAll(ctx, src, dst, &Transfer{})
		if err != nil {
			return err
		}
		if old := surelyGone(src, gone(from, to)); len(old) > 0 { // on air it may have recordings of its own
			_ = a.offAir(func() error {
				for _, p := range old {
					_ = dst.Delete(p)
				}
				return nil
			})
		}
	}
	return nil
}

// surelyGone asks again for the files that are not in the list of the main server: a folder that it cannot read for a moment is not there either.
func surelyGone(src storage.Driver, l []string) []string {
	return slices.DeleteFunc(l, func(p string) bool {
		there, err := storage.Exists(src, p)
		return there || err != nil
	})
}

// restoreLive replaces the database while the server is running. No station is on air here.
func (a *App) restoreLive(file string) error {
	var sessions []struct { // whoever is looking at this server stays signed in
		model.Session
		Email string
	}
	a.DB.Raw("SELECT s.*, u.email FROM sessions s JOIN users u ON u.id = s.user_id").Scan(&sessions)
	db, err := a.DB.DB()
	if err != nil {
		return err
	}
	if err := Restore(a.Cfg, file, &Asker{}); err != nil {
		return err
	}
	db.SetMaxIdleConns(0) // open connections remember the old tables
	db.SetMaxIdleConns(10)
	for _, s := range sessions { // the same number can be another person over there
		if a.DB.Model(&model.User{}).Select("id").Where("email = ?", s.Email).Scan(&s.UserID).RowsAffected == 1 {
			a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&s.Session)
		}
	}
	if err := a.loadSettings(); err != nil {
		return err
	}
	a.stopEngines()
	a.closeOpen()
	a.statusUnknown()
	return nil
}

func (a *App) stopEngines() {
	for _, e := range a.Engines() {
		a.dropEngine(e.id)
	}
}

// peerDriver reads the files of a storage of the main server.
type peerDriver struct {
	storage.Driver // everything else is never used
	cfg            *StandbyConfig
	id             uint
}

func (d *peerDriver) IsLocal() bool { return false }

func (d *peerDriver) Walk(ctx context.Context, fn func(storage.Info) error) error {
	res, err := askMain(ctx, d.cfg, "GET", fmt.Sprintf("files?storage=%d", d.id), nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	dec := json.NewDecoder(res.Body)
	for {
		var i storage.Info
		if err := dec.Decode(&i); err == io.EOF {
			return io.ErrUnexpectedEOF // the list was cut short
		} else if err != nil {
			return err
		}
		if i.Path == "" { // end of the list
			return nil
		}
		if i.Path != storage.Clean(i.Path) {
			return storage.ErrPath
		}
		if err := fn(i); err != nil {
			return err
		}
	}
}

// Stat only tells whether there is such a file. If the other server cannot tell, neither can this one.
func (d *peerDriver) Stat(p string) (storage.Info, error) {
	f, err := d.Open(p)
	if err != nil {
		return storage.Info{}, err
	}
	return storage.Info{Path: p}, f.Close()
}

type peerFile struct{ io.ReadCloser }

func (peerFile) Seek(int64, int) (int64, error) { return 0, errors.ErrUnsupported }

func (d *peerDriver) Open(p string) (io.ReadSeekCloser, error) {
	res, err := askMain(context.Background(), d.cfg, "GET", fmt.Sprintf("file?storage=%d&path=%s", d.id, url.QueryEscape(p)), nil)
	if err != nil {
		return nil, err
	}
	return peerFile{res.Body}, nil
}

// ---------------------------------------------------------------- switching

// TakeOver puts this server on air because a person asked for it.
func (a *App) TakeOver() { a.takeOver(true) }

func (a *App) takeOver(forced bool) {
	airMu.Lock()
	defer airMu.Unlock()
	st := a.StandbyState()
	if st == nil || st.Active {
		return
	}
	slog.Warn("the standby server goes on air", "forced", forced)
	a.changeStandby(func(s *StandbyState) { s.Active, s.Forced = true, forced })
	a.closeOpen()
	a.autostart()
	go a.tellAdmins(a.T("the_standby_server_is_on_air"), a.T("the_main_server_address_doesnt_answer", "address", st.Main))
}

// GiveBack takes this server off the air.
func (a *App) GiveBack() { a.giveBack(a.ctx) }

func (a *App) giveBack(ctx context.Context) {
	st := a.StandbyState()
	if st == nil || !st.Active {
		return
	}
	slog.Info("the main server is back: the standby server stops")
	if st.MainIP != "" {
		if !a.switchDNS(ctx, false) {
			return // it tries again: switching off now would leave listeners without a station
		}
		sleep(ctx, 90*time.Second) // time for players to move
	}
	a.changeStandby(func(s *StandbyState) { s.Active, s.Forced = false, false })
	a.stopEngines()
	go a.tellAdmins(a.T("the_main_server_is_back"), a.T("the_main_server_address_answers_again", "address", st.Main))
}

func (a *App) tellAdmins(subject, text string) {
	defer caught("standby")
	if !a.MailReady() {
		return
	}
	var to []string
	a.DB.Raw("SELECT DISTINCT u.email FROM users u JOIN user_roles ur ON ur.user_id = u.id JOIN roles r ON r.id = ur.role_id WHERE r.is_super").Scan(&to)
	for _, x := range to {
		if err := a.SendMail([]string{x}, subject, text); err != nil {
			slog.Warn("notice not sent", "err", err)
		}
	}
}

// ---------------------------------------------------------------- Cloudflare DNS

const cloudflareAPI = "https://api.cloudflare.com/client/v4"

func (a *App) cfCall(ctx context.Context, token, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, method, cmp.Or(a.Cfg.CloudflareAPI, cloudflareAPI)+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r struct {
		Success bool
		Errors  []struct{ Message string }
		Result  json.RawMessage
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r); err != nil {
		return i18n.Err("cloudflare_gave_an_answer_that_cant", "status", res.Status)
	}
	if !r.Success {
		m := res.Status
		if len(r.Errors) > 0 {
			m = r.Errors[0].Message
		}
		return i18n.Err("cloudflare_refused_error", "error", m)
	}
	return json.Unmarshal(r.Result, out)
}

type cfRecord struct{ ID, Content, zone string }

func (a *App) cfFind(ctx context.Context, token, name string) (*cfRecord, error) {
	parts := strings.Split(name, ".")
	for i := 0; i+1 < len(parts); i++ {
		var zones []struct{ ID string }
		if err := a.cfCall(ctx, token, "GET", "/zones?name="+url.QueryEscape(strings.Join(parts[i:], ".")), nil, &zones); err != nil {
			return nil, err
		}
		if len(zones) == 0 {
			continue
		}
		var rs []cfRecord
		if err := a.cfCall(ctx, token, "GET", "/zones/"+zones[0].ID+"/dns_records?type=A&name="+url.QueryEscape(name), nil, &rs); err != nil {
			return nil, err
		}
		if len(rs) == 0 {
			break
		}
		rs[0].zone = zones[0].ID
		return &rs[0], nil
	}
	return nil, i18n.Err("there_is_no_a_record", "name", name)
}

// CheckDNS tries the key without changing anything, and returns the address in the record.
func (a *App) CheckDNS(ctx context.Context, token, name string) (string, error) {
	r, err := a.cfFind(ctx, token, name)
	if err != nil {
		return "", err
	}
	return r.Content, nil
}

// switchDNS points the name to this server, or back to the main one.
func (a *App) switchDNS(ctx context.Context, here bool) bool {
	st := a.StandbyState()
	if st == nil || st.DNSToken == "" {
		return true
	}
	err := func() error {
		r, err := a.cfFind(ctx, st.DNSToken, st.DNSName)
		if err != nil {
			return err
		}
		ip := st.MainIP
		if here {
			if ip = st.DNSIP; ip == "" {
				if ip, err = a.publicIP(ctx); err != nil {
					return err
				}
			}
			if r.Content == ip {
				return nil
			}
		}
		if err := a.cfCall(ctx, st.DNSToken, "PATCH", "/zones/"+r.zone+"/dns_records/"+r.ID, map[string]string{"content": ip}, &struct{}{}); err != nil {
			return err
		}
		slog.Info("DNS record changed", "name", st.DNSName, "to_this_server", here)
		a.changeStandby(func(s *StandbyState) {
			if s.MainIP = ""; here {
				s.MainIP = r.Content
			}
		})
		return nil
	}()
	a.changeStandby(func(s *StandbyState) {
		if s.DNSError = ""; err != nil {
			s.DNSError = i18n.Pack(err)
		}
	})
	if err != nil {
		slog.Warn("DNS record not changed", "err", err)
	}
	return err == nil
}

func (a *App) publicIP(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://1.1.1.1/cdn-cgi/trace", nil)
	res, err := a.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	for _, l := range strings.Split(string(b), "\n") {
		if ip, ok := strings.CutPrefix(l, "ip="); ok && net.ParseIP(ip).To4() != nil {
			return ip, nil
		}
	}
	return "", i18n.Err("the_address_of_this_server_cant")
}
