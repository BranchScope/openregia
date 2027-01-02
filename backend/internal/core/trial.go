package core

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/shirou/gopsutil/v4/disk"
	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/vault"
)

// A backup that nobody has ever opened may not open. Once a week, at night, the last one is taken from where it was sent, and
// brought back for real into a database of its own, which is deleted right after: see if the tables, the rows, the secrets and the
// music are there. The radio's own database is only read.
//
// What is in the file may have been changed by whoever can write in that storage, and here nobody is looking: so it is written by
// a database user made for the occasion, who owns that database and can do nothing else.

const (
	trialsRow  = "backup_trials"
	trialsKept = 10
	trialMost  = 3 * time.Hour
	trialEvery = 7 * 24 * time.Hour
	trialRoom  = 1 << 30 // free disk that stays free
	trialFar   = 5 << 30 // from a storage on the internet, every week, the music in a backup bigger than this is not read
)

// Trial is what came out of trying the backups.
type Trial struct {
	At      time.Time   `json:"at"`
	Seconds int         `json:"seconds"`
	ByHand  bool        `json:"by_hand"`
	Parts   []TrialPart `json:"parts"`
}

// TrialPart is one backup that was tried.
type TrialPart struct {
	Kind      string    `json:"kind"` // backup, continuous
	Storage   string    `json:"storage"`
	File      string    `json:"file"`
	Size      int64     `json:"size"`
	Made      time.Time `json:"made"` // of the continuous one: the moment it gives back
	Encrypted bool      `json:"encrypted"`
	Tables    int       `json:"tables"`
	Rows      int       `json:"rows"`
	Changes   int       `json:"changes"` // that came after the daily copy
	Secrets   int       `json:"secrets"`
	Pictures  int       `json:"pictures"`
	Tracks    int       `json:"tracks"`
	Partial   bool      `json:"partial"` // the music in it was not read
	Error     string    `json:"error"`
	Untried   bool      `json:"untried"` // it was not even opened: the error is about this server, not about the backup
}

// TrialWork is how far it has gone.
type TrialWork struct {
	Kind  string `json:"kind"`
	Step  string `json:"step"` // reading, checking, stopped
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Error string `json:"error"` // why it was stopped
}

type trialOrders struct {
	Kind     string `json:"kind"`
	Storage  uint   `json:"storage"`
	Database string `json:"database"` // where to bring it back
	All      bool   `json:"all"`      // the music too, however much it is
	Server   string `json:"server"`
	Chain    string `json:"chain"` // the continuous backup must have at least this piece
	Number   int64  `json:"number"`
}

type trialLine struct {
	Work *TrialWork `json:"work,omitempty"`
	Part *TrialPart `json:"part,omitempty"`
}

// Failed is the first thing that went wrong. Empty: all is well.
func (t *Trial) Failed() string {
	for _, p := range t.Parts {
		if p.Error != "" && !p.Untried {
			return p.Error
		}
	}
	return ""
}

// Trials are the last ones, the newest first.
func (a *App) Trials() []Trial {
	out := []Trial{}
	var row model.SettingRow
	if a.DB.Where("key = ?", trialsRow).Limit(1).Find(&row).RowsAffected > 0 {
		_ = json.Unmarshal(row.Value, &out)
	}
	return out
}

// TrialWork tells how it is going. nil: nothing is being tried.
func (a *App) TrialWork() *TrialWork { return a.trying.Load() }

// TrialTrouble is for who looks after the server, until a trial goes well.
func (a *App) TrialTrouble() *Warning {
	if !a.Settings().BackupTest {
		return nil
	}
	if l := a.Trials(); len(l) > 0 && l[0].Failed() != "" {
		return &Warning{"trial", i18n.Note("the_last_backup_did_not_pass_its_test", "error", l[0].Failed()), i18n.Note("make_a_new_backup_and_test_it")}
	}
	return nil
}

// ---------------------------------------------------------------- when

// scheduledTrial tries the backups once a week, in the hours after they are made.
func (a *App) scheduledTrial() {
	s := a.Settings()
	if !s.BackupTest || !s.BackupEnabled && !s.BackupContinuous {
		return
	}
	var last time.Time
	if l := a.Trials(); len(l) > 0 {
		last = l[0].At
	}
	if !trialDue(time.Now(), last, a.lastCopy(s)) {
		return
	}
	ctx, leave, err := a.apart.begin(a, "trial", trialMost)
	if err != nil { // somebody is live, perhaps: in ten minutes
		return
	}
	defer leave()
	a.tryBackups(ctx, false)
}

// lastCopy is when the last backup was made. Zero: there is none yet.
func (a *App) lastCopy(s *Settings) (t time.Time) {
	if s.BackupEnabled {
		return deref(s.BackupLast)
	}
	a.moments.mu.Lock()
	defer a.moments.mu.Unlock()
	if l := a.moments.line; l != nil && l.Safe {
		t, _ = time.Parse(momentStamp, l.Chain)
	}
	return t
}

// trialDue: soon after a backup, which is at night unless the computer is off then. Somebody who is live every night makes it wait,
// but not for ever.
func trialDue(now, last, made time.Time) bool {
	ago, since := now.Sub(last), now.Sub(made)
	if made.IsZero() || ago < trialEvery-12*time.Hour || since < 10*time.Minute {
		return false
	}
	return since < 4*time.Hour || !last.IsZero() && ago > trialEvery+3*24*time.Hour
}

// StartTrial tries the backups now.
func (a *App) StartTrial() error {
	ctx, leave, err := a.apart.begin(a, "trial", trialMost)
	if err != nil {
		return err
	}
	a.trying.Store(&TrialWork{Kind: "backup", Step: "reading"})
	go func() {
		defer caught("trial")
		defer leave()
		a.tryBackups(ctx, true)
	}()
	return nil
}

func (a *App) tryBackups(ctx context.Context, byHand bool) {
	t := Trial{At: time.Now(), ByHand: byHand, Parts: []TrialPart{}}
	for _, o := range a.whatToTry(byHand) {
		p, err := a.tryOne(ctx, o)
		if why := context.Cause(ctx); why != nil && why != errLate { // the backup has nothing to do with it: another time
			slog.Info("the trial of the backups was stopped", "why", why)
			a.trying.Store(&TrialWork{Kind: o.Kind, Step: "stopped", Error: i18n.Pack(why)})
			return
		}
		if err != nil {
			p.Error = Explain(err)
		}
		t.Parts = append(t.Parts, p)
	}
	t.Seconds = int(time.Since(t.At).Seconds())
	before := a.Trials()
	if err := putRow(a.DB, trialsRow, append([]Trial{t}, before[:min(len(before), trialsKept-1)]...)); err != nil {
		slog.Error("the result of the trial could not be written", "err", err)
	}
	a.trying.Store(nil)
	if i := slices.IndexFunc(t.Parts, func(p TrialPart) bool { return p.Untried }); i >= 0 {
		slog.Warn("a backup could not be tried", "err", i18n.Show("en", t.Parts[i].Error))
	} else if t.Failed() == "" {
		slog.Info("the backups open", "seconds", t.Seconds, "backups", len(t.Parts))
	}
	if t.Failed() == "" {
		return
	}
	slog.Error("a backup did not pass its trial", "err", i18n.Show("en", t.Failed()))
	if !byHand {
		a.Tell(0, "logs", func(lang string) string {
			return "🧯 " + i18n.T(lang, "the_last_backup_did_not_pass_its_test", "error", t.Failed()) + "\n" + i18n.T(lang, "make_a_new_backup_and_test_it")
		})
	}
}

// whatToTry are the last backup of the storage that gets them, and the continuous one.
func (a *App) whatToTry(byHand bool) (out []trialOrders) {
	s := a.Settings()
	var first model.StorageLocation
	a.DB.Where("type = ?", model.StoreBackup).Order("id").Limit(1).Find(&first)
	if s.BackupEnabled || byHand && !s.BackupContinuous {
		out = append(out, trialOrders{Kind: "backup", Storage: cmp.Or(s.BackupStorageID, first.ID), All: byHand})
	}
	if s.BackupContinuous && s.BackupContinuousID != "" {
		o := trialOrders{Kind: "continuous", Storage: cmp.Or(s.BackupContinuousStorage, first.ID), Server: s.BackupContinuousID}
		a.moments.mu.Lock()
		if l, st := a.moments.line, a.moments.state.Load(); l != nil && l.Safe && l.Rows > 0 && st != nil && st.Waiting == 0 {
			o.Chain, o.Number = l.Chain, l.Number
		}
		a.moments.mu.Unlock()
		out = append(out, o)
	}
	return out
}

// ---------------------------------------------------------------- the throwaway database

// trialName is always the same, so that what a sudden stop leaves behind is found at the next start.
func (a *App) trialName() string {
	u, err := url.Parse(a.Cfg.DatabaseURL)
	if err != nil {
		return "openregia_trial"
	}
	return "openregia_trial_" + HashToken(u.Path)[:10]
}

// makeThrowaway creates a database, and the only user who can write in it. doors: how many connections it may have.
func (a *App) makeThrowaway(ctx context.Context, doors int) (address string, err error) {
	if err := a.dropThrowaway(ctx); err != nil {
		return "", err
	}
	u, err := url.Parse(a.Cfg.DatabaseURL)
	if err != nil {
		return "", err
	}
	db := a.DB.WithContext(ctx)
	var me struct{ Super, Able bool }
	if err := db.Raw(`SELECT rolsuper AS super, rolcreatedb AND rolcreaterole AS able FROM pg_roles WHERE rolname = current_user`).Scan(&me).Error; err != nil {
		return "", err
	}
	if !me.Super && !me.Able {
		return "", i18n.Err("the_database_user_cannot_make_a_test_database", "user", u.User.Username())
	}
	name, password := a.trialName(), HashToken(Token(24))
	n := quoteName(name)
	todo := []string{fmt.Sprintf("CREATE ROLE %s LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE CONNECTION LIMIT %d PASSWORD '%s' VALID UNTIL '%s'", n, doors, password, time.Now().Add(trialMost+time.Hour).UTC().Format(time.RFC3339))}
	if !me.Super {
		todo = append(todo, "GRANT "+n+" TO CURRENT_USER")
	}
	todo = append(todo, "CREATE DATABASE "+n+" OWNER "+n+" TEMPLATE template0 ENCODING 'UTF8'", "REVOKE ALL ON DATABASE "+n+" FROM PUBLIC")
	quiet := db.Session(&gorm.Session{Logger: db.Logger.LogMode(1)}) // the password does not go in the logs
	for _, q := range todo {
		if err := quiet.Exec(q).Error; err != nil {
			return "", i18n.Err("the_test_database_could_not_be_made_error", "error", err)
		}
	}
	at := *u
	at.User, at.Path = url.UserPassword(name, password), "/"+name
	return at.String(), nil
}

// dropThrowaway takes it away, whoever is using it.
func (a *App) dropThrowaway(ctx context.Context) error {
	name := a.trialName()
	var there, known bool
	if err := a.DB.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = ?), EXISTS (SELECT 1 FROM pg_roles WHERE rolname = ?)`, name, name).Row().Scan(&there, &known); err != nil {
		return err
	}
	if there {
		if err := a.DB.WithContext(ctx).Exec("DROP DATABASE IF EXISTS " + quoteName(name) + " WITH (FORCE)").Error; err != nil {
			return err
		}
	}
	if known {
		return a.DB.WithContext(ctx).Exec("DROP ROLE IF EXISTS " + quoteName(name)).Error
	}
	return nil
}

// tidyTrial deletes at the start what a sudden stop left behind.
func (a *App) tidyTrial() {
	if a.Passive() {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	if err := a.dropThrowaway(ctx); err != nil && a.ctx.Err() == nil {
		slog.Warn("the database of a trial of the backups is still there", "name", a.trialName(), "err", err)
	}
}

func (a *App) freeDisk() uint64 { return freeAt(a.Cfg.DataDir) }

func freeAt(dir string) uint64 {
	d, err := disk.Usage(dir)
	if err != nil {
		return 1 << 62
	}
	return d.Free
}

// HasRoom tells whether that many bytes fit, leaving some for the database.
func (a *App) HasRoom(n int64) bool { return a.freeDisk() >= uint64(max(n, 0))+backupRoom }

// tryOne makes room for a backup, has it tried, and cleans up.
func (a *App) tryOne(ctx context.Context, o trialOrders) (p TrialPart, err error) {
	p = TrialPart{Kind: o.Kind, Made: time.Now(), Untried: true}
	var l model.StorageLocation
	if a.DB.Where("type = ?", model.StoreBackup).Limit(1).Find(&l, o.Storage).RowsAffected == 0 {
		return p, i18n.Err("no_storage_for_backups")
	}
	p.Storage = l.Name
	var size uint64
	if err := a.DB.WithContext(ctx).Raw(`SELECT pg_database_size(current_database())`).Row().Scan(&size); err != nil {
		return p, err
	}
	if need, free := 2*size+trialRoom, a.freeDisk(); free < need {
		return p, i18n.Err("testing_the_backup_needs_n_gb", "need", gb(need), "free", gb(free))
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if e := a.dropThrowaway(ctx); e != nil {
			slog.Warn("the database of the trial is still there: it goes at the next start", "err", e)
		}
	}()
	if o.Database, err = a.makeThrowaway(ctx, 8); err != nil {
		return p, err
	}
	ctx, full := context.WithCancelCause(ctx)
	defer full(nil)
	go func() { // a file that grows while it opens must not take the disk of the radio
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if free := a.freeDisk(); free < trialRoom {
					full(i18n.Err("testing_the_backup_needs_n_gb", "need", gb(2*size+trialRoom), "free", gb(free)))
				}
			}
		}
	}()
	orders, err := json.Marshal(o)
	if err != nil {
		return p, err
	}
	p.Untried = false
	err = runApart(ctx, "test-backup", bytes.NewReader(orders), func(b []byte) {
		var x trialLine
		if json.Unmarshal(b, &x) != nil {
			return
		}
		if x.Work != nil {
			a.trying.Store(x.Work)
		}
		if x.Part != nil {
			x.Part.Storage = p.Storage
			p = *x.Part
		}
	})
	return p, err
}

// ---------------------------------------------------------------- the one who reads

// TryBackup is what the other copy of the program does: it brings a backup back into the database it is given, and tells what it
// has found.
func TryBackup(ctx context.Context, in io.Reader, out io.Writer) error {
	var o trialOrders
	if err := json.NewDecoder(in).Decode(&o); err != nil {
		return errors.New("this command is for OpenRegia itself: the button is in System > Backups")
	}
	a, err := Attach(LoadConfig())
	if err != nil {
		return err
	}
	a.ctx, a.stop = context.WithCancel(ctx)
	defer a.stop()
	t := &tester{a: a, orders: o, to: Config{DatabaseURL: o.Database, DataDir: a.Cfg.DataDir}, part: TrialPart{Kind: o.Kind, Made: time.Now()}, files: map[string]int64{}}
	said := json.NewEncoder(out)
	t.say = func(w TrialWork) { w.Kind = o.Kind; _ = said.Encode(trialLine{Work: &w}) }
	if err := t.run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t.part.Error = Explain(err)
	}
	return said.Encode(trialLine{Part: &t.part})
}

type tester struct {
	a      *App
	orders trialOrders
	to     Config // the throwaway database
	part   TrialPart
	files  map[string]int64 // what is in the archive besides the database
	sqlAt  time.Time        // when the database was copied
	later  string           // the file with the changes that came after
	say    func(TrialWork)
}

func (t *tester) run() error {
	in, err := t.open()
	if err != nil {
		return err
	}
	defer in.Close()
	defer func() {
		if t.later != "" {
			os.Remove(t.later)
		}
	}()
	seen := &counted{r: in, every: func(n int64) { t.say(TrialWork{Step: "reading", Done: n, Total: t.part.Size}) }}
	rows, err := t.read(seen)
	if err != nil {
		return err
	}
	t.say(TrialWork{Step: "checking"})
	return t.check(rows)
}

// open finds the last backup. Of the continuous one it puts the pieces together, as for going back to this moment.
func (t *tester) open() (io.ReadCloser, error) {
	a, o := t.a, t.orders
	if o.Kind == "backup" {
		var l model.StorageLocation
		if err := a.DB.First(&l, o.Storage).Error; err != nil {
			return nil, i18n.Err("storage_not_found")
		}
		list, err := a.backupsIn(&l)
		if err != nil {
			return nil, i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
		}
		if len(list) == 0 {
			return nil, i18n.Err("there_is_no_backup_in", "storage", l.Name)
		}
		b := list[0]
		t.part.File, t.part.Size, t.part.Made, t.part.Encrypted = b.Path, b.Size, b.CreatedAt, b.Encrypted
		d, err := a.Driver(l.ID)
		if err != nil {
			return nil, err
		}
		t.part.Partial = !o.All && !d.IsLocal() && b.Size > trialFar
		return d.Open(b.Path)
	}
	if err := a.wholeLine(o); err != nil {
		return nil, err
	}
	tmp := a.Path("tmp", Token(8)+backupEnd)
	defer os.Remove(tmp) // it stays there as long as it is open
	got, err := a.momentFile(a.ctx, Back{Storage: o.Storage, Server: o.Server, At: time.Now()}, tmp, false, func(done, total int) {
		t.say(TrialWork{Step: "reading", Done: int64(done), Total: int64(total)})
	})
	if errors.Is(err, vault.ErrWrong) {
		err = i18n.Err("this_backup_opens_with_another_key")
	}
	if err != nil {
		return nil, err
	}
	t.part.Made, t.part.Encrypted = got, a.Settings().BackupEncrypt
	f, err := os.Open(tmp)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err == nil {
		t.part.Size = fi.Size()
	}
	return f, nil
}

// wholeLine checks that no piece of the continuous backup is missing, up to the last one that was sent.
func (a *App) wholeLine(o trialOrders) error {
	d, err := a.Driver(o.Storage)
	if err != nil {
		return err
	}
	l, err := chains(d, o.Server)
	if err != nil {
		return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
	}
	for _, c := range slices.Backward(l) {
		base, list, err := pieces(d, o.Server, c.name)
		if err != nil {
			return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
		}
		if base == "" && c.name != o.Chain { // it is being sent right now
			continue
		}
		whole := base != ""
		for i := range list {
			whole = whole && list[i].number == list[0].number+int64(i)
		}
		if c.name == o.Chain && (len(list) == 0 || list[len(list)-1].number < o.Number) {
			whole = false
		}
		if !whole {
			return i18n.Err("a_piece_of_the_continuous_backup_is_missing")
		}
		return nil
	}
	return i18n.Err("there_is_nothing_that_old")
}

// counted tells how much has been read, every now and then.
type counted struct {
	r     io.Reader
	n     int64
	last  time.Time
	every func(int64)
}

func (c *counted) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	if time.Since(c.last) > time.Second {
		c.last = time.Now()
		c.every(c.n)
	}
	return n, err
}

// read goes through the archive from the beginning to the end, and brings the database back.
func (t *tester) read(in io.Reader) (rows map[string]int, err error) {
	r, err := openPiece(in, vault.NewOpener(t.a.Keys.Keys(), ""))
	if errors.Is(err, vault.ErrWrong) {
		return nil, i18n.Err("this_backup_opens_with_another_key")
	}
	damaged := func(err error) error { return i18n.Err("the_copy_is_damaged_error", "error", err) }
	if err != nil {
		if why := errors.Unwrap(err); why != nil {
			err = damaged(why)
		}
		return nil, err
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, damaged(err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.ToSlash(filepath.Clean(h.Name))
		first, _, _ := strings.Cut(name, "/")
		switch {
		case name == "database.sql":
			t.sqlAt = h.ModTime
			if rows, err = t.pour(tr); err != nil {
				return nil, err
			}
		case name == "changes.jsonl":
			t.later = t.a.Path("tmp", Token(8)+".jsonl")
			if err := save(t.later, tr); err != nil {
				return nil, damaged(err)
			}
		case first == "art" || first == "branding":
			t.part.Pictures++
		case !slices.Contains(alwaysKept, first):
			if t.part.Partial {
				return rows, nil
			}
			t.files[name] = h.Size
		}
	}
	if _, err := io.Copy(io.Discard, r); err != nil { // the sum at the end
		return nil, damaged(err)
	}
	if rows == nil {
		return nil, i18n.Err("the_database_is_missing")
	}
	return rows, nil
}

// pour writes the database of the backup in the throwaway one, and tells how many rows each table should have.
func (t *tester) pour(from io.Reader) (map[string]int, error) {
	env, err := Bare(t.to).pgEnv()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(t.a.ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "psql", "-X", "-v", "ON_ERROR_STOP=1", "--single-transaction", "-q", "-f", "-")
	// One core at a time, and nobody waits for the disk: if the power goes, this database goes too.
	cmd.Env = append(env, "PGOPTIONS=-c client_min_messages=warning -c synchronous_commit=off -c max_parallel_maintenance_workers=0 -c max_parallel_workers_per_gather=0 -c jit=off")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	var said lastWords
	cmd.Stderr = &said
	to, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := copied{rows: map[string]int{}}
	err = onlySQL(to, from, c.line)
	if err != nil && !errors.Is(err, syscall.EPIPE) { // it ends here: what was written must not become final
		cancel()
		_ = cmd.Wait()
		return nil, i18n.Err("the_copy_is_damaged_error", "error", err)
	}
	to.Close()
	if err := cmd.Wait(); err != nil {
		return nil, i18n.Err("restoring_the_database_failed_error", "error", cmp.Or(said.String(), err.Error()))
	}
	return c.rows, nil
}

// copied counts the rows of each table while its text goes by.
type copied struct {
	table string
	rows  map[string]int
}

func (c *copied) line(b []byte) {
	if c.table == "" {
		if rest, ok := bytes.CutPrefix(b, []byte("COPY public.")); ok {
			name, _, _ := bytes.Cut(rest, []byte(" ("))
			c.table = strings.Trim(string(name), `"`)
			c.rows[c.table] = 0
		}
		return
	}
	if bytes.Equal(bytes.TrimRight(b, "\r\n"), []byte(`\.`)) {
		c.table = ""
		return
	}
	c.rows[c.table]++
}

// ---------------------------------------------------------------- what should be there

func (t *tester) check(want map[string]int) error {
	at, err := pgxConfig(t.to.DatabaseURL)
	if err != nil {
		return err
	}
	db := stdlib.OpenDB(*at)
	defer db.Close()
	for _, n := range []string{"stations", "users", "media", "playlists", "setting_rows"} {
		if _, ok := want[n]; !ok {
			return i18n.Err("the_backup_has_no_table_named", "table", n)
		}
	}
	if err := t.count(db, want); err != nil {
		return err
	}
	if t.later != "" {
		if t.part.Changes, err = countLines(t.later); err != nil {
			return err
		}
	}
	if err := applyChanges(t.to, t.later); err != nil {
		return i18n.Err("restoring_the_database_failed_error", "error", err)
	}
	if t.part.Changes > 0 {
		t.part.Rows = 0
		if err := t.count(db, nil); err != nil {
			return err
		}
	}
	if err := t.old(db); err != nil {
		return err
	}
	if err := t.secrets(db); err != nil {
		return err
	}
	if t.part.Pictures == 0 && t.a.hasPictures(t.before()) {
		return i18n.Err("the_pictures_are_not_in_the_backup")
	}
	return t.music(db)
}

// before is a moment when what is in the backup was certainly already there: copying a big database takes a while.
func (t *tester) before() time.Time {
	if t.sqlAt.IsZero() || t.part.Changes > 0 {
		return t.part.Made.Add(-time.Hour)
	}
	return t.sqlAt.Add(-time.Hour)
}

// count counts the rows of every table, and compares them with the ones that were written.
func (t *tester) count(db *sql.DB, want map[string]int) error {
	rows, err := db.QueryContext(t.a.ctx, `SELECT relname FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace AND relname NOT LIKE 'openregia\_%' ORDER BY 1`)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return errors.Join(err, rows.Close())
		}
		names = append(names, n)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, name := range names {
		var n int
		if err := db.QueryRowContext(t.a.ctx, "SELECT count(*) FROM public."+quoteName(name)).Scan(&n); err != nil {
			return err
		}
		if want != nil && n != want[name] {
			return i18n.Err("a_table_did_not_come_back_whole", "table", name, "n", n, "want", want[name])
		}
		t.part.Rows += n
	}
	for name := range want {
		if !strings.HasPrefix(name, "openregia_") && !slices.Contains(names, name) {
			return i18n.Err("the_backup_has_no_table_named", "table", name)
		}
	}
	t.part.Tables = len(names)
	return nil
}

// old looks in the backup for what the radio had long before it, and still has: a backup can be in perfect order, and empty.
func (t *tester) old(db *sql.DB) error {
	for _, x := range []struct{ table, name string }{{"stations", "stations"}, {"users", "users"}, {"playlists", "playlists"}} {
		var ids []int64
		if err := t.a.DB.WithContext(t.a.ctx).Table(x.table).Where("created_at < ?", t.before()).Pluck("id", &ids).Error; err != nil {
			return err
		}
		var missing int
		list, _ := json.Marshal(ids)
		if err := db.QueryRowContext(t.a.ctx, `SELECT count(*) FROM jsonb_array_elements_text($1::jsonb) v(id) WHERE NOT EXISTS (SELECT 1 FROM public.`+quoteName(x.table)+` t WHERE t.id = v.id::bigint)
			AND v.id::bigint <= coalesce((SELECT max(id) FROM public.`+quoteName(x.table)+`), 9223372036854775807)`, string(list)).Scan(&missing); err != nil {
			return err
		}
		if missing > 0 {
			return i18n.Err("n_things_are_not_in_the_backup", "n", missing, "what", i18n.Note(x.name))
		}
	}
	return nil
}

// secrets opens every one with the keys of this server. One that the radio itself can't open today is not a fault of the backup.
func (t *tester) secrets(db *sql.DB) error {
	type secret struct {
		place, text, live string
		id                any
	}
	var list []secret
	for _, c := range secretColumns() {
		var there bool
		if err := db.QueryRowContext(t.a.ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)`, c.table, c.name).Scan(&there); err != nil {
			return err
		}
		if !there { // it came with a later version
			continue
		}
		rows, err := db.QueryContext(t.a.ctx, "SELECT id, "+c.text()+" FROM public."+quoteName(c.table)+" WHERE coalesce("+c.text()+", '') NOT IN ('', '{}', '[]')")
		if err != nil {
			return err
		}
		for rows.Next() {
			s := secret{place: c.place(), live: "SELECT EXISTS (SELECT 1 FROM " + quoteName(c.table) + " WHERE id = ? AND " + c.text() + " = ?)"}
			var id int64
			if err := rows.Scan(&id, &s.text); err != nil {
				return errors.Join(err, rows.Close())
			}
			s.id = id
			list = append(list, s)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	for key, fields := range rowSecrets {
		for _, f := range fields {
			var v sql.NullString
			if err := db.QueryRowContext(t.a.ctx, `SELECT value->>$2 FROM public.setting_rows WHERE key = $1`, key, f).Scan(&v); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if v.String != "" {
				list = append(list, secret{key + "." + f, v.String, "SELECT EXISTS (SELECT 1 FROM setting_rows WHERE key = ? AND value->>'" + f + "' = ?)", key})
			}
		}
	}
	shut := 0
	for _, s := range list {
		if v, err := t.a.Keys.Open(s.place, s.text); err == nil && !vault.Locked(v) {
			t.part.Secrets++
			continue
		}
		var same bool
		if err := t.a.DB.Raw(s.live, s.id, s.text).Row().Scan(&same); err != nil || !same {
			shut++
		}
	}
	if shut > 0 {
		return i18n.Err("n_secrets_do_not_open", "n", shut)
	}
	return nil
}

func (a *App) hasPictures(before time.Time) (found bool) {
	for _, d := range []string{"art", "branding"} {
		_ = filepath.WalkDir(a.Path(d), func(_ string, e os.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
				return nil
			}
			if fi, err := e.Info(); err == nil && fi.ModTime().Before(before) {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
	}
	return found
}

// music looks for the tracks, when the backup has them: the ones on this server, each with its size.
func (t *tester) music(db *sql.DB) error {
	if t.part.Partial || !strings.Contains(t.part.File, "-full-") {
		return nil
	}
	rows, err := db.QueryContext(t.a.ctx, `SELECT l.path, m.path, m.size FROM public.media m JOIN public.storage_locations l ON l.id = m.storage_id WHERE l.adapter IN ('', 'local')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	missing, which := 0, ""
	for rows.Next() {
		var root, p string
		var size int64
		if err := rows.Scan(&root, &p, &size); err != nil {
			return err
		}
		rel, err := filepath.Rel(t.a.Cfg.DataDir, root)
		if err != nil || strings.HasPrefix(rel, "..") { // another disk: it is not in the backups
			continue
		}
		if got, ok := t.files[filepath.ToSlash(rel)+"/"+storage.Clean(p)]; ok && got == size {
			t.part.Tracks++
		} else if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(storage.Clean(p)))); err == nil && fi.Size() == size && fi.ModTime().Before(t.before()) { // still here, and it was here then
			missing++
			which = p
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if missing > 0 {
		return i18n.Err("n_tracks_are_not_in_the_backup", "n", missing, "name", which)
	}
	return nil
}

func countLines(file string) (n int, err error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	b := make([]byte, 1<<16)
	for {
		k, err := f.Read(b)
		n += bytes.Count(b[:k], []byte("\n"))
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
	}
}
