package core

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/klauspost/compress/gzip"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/vault"
)

// The continuous backup. Once a day a whole copy of the data leaves for the storage, and after it, every few seconds, only the
// rows that have changed: the copy and the changes up to a moment give back everything as it was then.
//
// The database itself takes note of what changes: a trigger writes the table and the key of the row, nothing else. Here the notes
// become a file with those rows as they are now, all read in the same instant. The file is on the disk before the notes are
// deleted, and stays there until the storage has it: if the storage does not answer, nothing is lost and nobody waits.
//
// In the storage: continuous/<server>/<moment of the copy>/base.tar.gz, and next to it <number>_<moment>.tar.gz.

const (
	momentsDir      = "continuous"
	momentsBase     = "base"
	momentStamp     = "20060102T150405Z"
	momentsEvery    = 20 * time.Second
	momentsBatch    = 2000
	momentsPatience = 3 * time.Hour // a storage that does not answer for longer than this needs somebody
)

// notCopied are the tables whose changes do not leave: how the computer is doing, who is signed in, what can be worked out again. The daily copy has them.
var notCopied = []string{"vitals", "listener_days", "viewer_samples", "sessions", "login_tokens", "media_sounds", "media_singings"}

// Moments is the continuous backup of this server.
type Moments struct {
	mu    sync.Mutex // one thing at a time: writing, sending, going back
	on    bool       // the database is taking notes
	begun bool       // the notes were looked at, since the program started
	line  *momentLine
	state atomic.Pointer[MomentsState]
	going atomic.Pointer[MomentsWork]
	again chan struct{} // start the program again
}

// MomentsState is how the continuous backup is doing.
type MomentsState struct {
	Sent    *time.Time `json:"sent"`    // up to when everything is in the storage
	Waiting int        `json:"waiting"` // files that have not left yet
	Error   string     `json:"error"`
	failing time.Time  // since when
}

// MomentsWork is how far the return to a moment has gone.
type MomentsWork struct {
	Step  string     `json:"step"` // reading, writing, done, failed
	Done  int        `json:"done"`
	Total int        `json:"total"`
	Got   *time.Time `json:"got"` // the moment it went back to
	File  string     `json:"file"`
	Error string     `json:"error"`
	Wrong bool       `json:"wrong"` // the code is needed, or it was not the right one
}

// momentLine is where we are, kept on the disk: a database that comes from somewhere else is recognized by its number.
type momentLine struct {
	Server  string    `json:"server"`
	Storage uint      `json:"storage"`
	Chain   string    `json:"chain"`          // the copy the changes follow
	Before  string    `json:"before"`         // the one before it: it goes on too, until the new one is in the storage
	Safe    bool      `json:"safe"`           // the copy is in the storage
	Number  int64     `json:"number"`         // of the last file
	Rows    int       `json:"rows"`           // changed since the copy
	Schema  string    `json:"schema"`         // the shape of the tables
	Files   time.Time `json:"files"`          // the pictures up to here have left
	Sent    time.Time `json:"sent,omitempty"` // the last change in the storage
}

func (a *App) momentsPath(p ...string) string { return a.Path(append([]string{momentsDir}, p...)...) }

func (a *App) saveLine() error {
	b, _ := json.Marshal(a.moments.line)
	tmp := a.momentsPath("line.json.tmp")
	if err := os.MkdirAll(a.momentsPath(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.momentsPath("line.json"))
}

// MomentsState tells how it is going. nil: it is off.
func (a *App) MomentsState() *MomentsState { return a.moments.state.Load() }

// MomentsWork tells how the last return to a moment is going.
func (a *App) MomentsWork() *MomentsWork { return a.moments.going.Load() }

// Again is closed when the program has to start again: the data is not the one it knew.
func (a *App) Again() <-chan struct{} { return a.moments.again }

func (a *App) runMoments() {
	t := time.NewTicker(momentsEvery)
	defer t.Stop()
	for {
		a.followChanges()
		select {
		case <-t.C:
		case <-a.ctx.Done():
			return
		}
	}
}

// followChanges sends what has changed since the last time.
func (a *App) followChanges() {
	m := &a.moments
	m.mu.Lock()
	defer m.mu.Unlock()
	if !a.Settings().BackupContinuous || a.Passive() {
		if m.on || !m.begun {
			if err := a.stopNotes(); err != nil {
				slog.Warn("the database goes on taking notes for the continuous backup", "err", err)
				return
			}
		}
		m.on, m.begun, m.line = false, true, nil
		m.state.Store(nil)
		return
	}
	st := MomentsState{}
	err := a.writeChanges(false)
	if err == nil {
		err = a.sendChanges()
	}
	if err != nil && a.ctx.Err() == nil {
		st.Error = i18n.Pack(err)
		old := m.state.Load()
		if st.failing = time.Now(); old != nil && old.Error != "" {
			st.failing = old.failing
		}
		if old == nil || old.Error != st.Error {
			slog.Warn("the continuous backup is waiting", "err", err)
		}
	}
	if m.line != nil {
		if !m.line.Sent.IsZero() {
			st.Sent = &m.line.Sent
		}
		for _, c := range []string{m.line.Before, m.line.Chain} {
			if c != "" {
				l, _ := os.ReadDir(a.momentsPath(c))
				st.Waiting += len(l)
			}
		}
	}
	if st.Waiting == 0 && st.Error == "" && m.line != nil && m.line.Safe { // nothing has changed since
		now := time.Now()
		st.Sent = &now
	}
	m.state.Store(&st)
}

// ---------------------------------------------------------------- the notes

const momentsFunction = `
CREATE TABLE IF NOT EXISTS openregia_changes (id bigserial PRIMARY KEY, tbl text NOT NULL, key jsonb);
CREATE TABLE IF NOT EXISTS openregia_sent (n bigint NOT NULL);
CREATE OR REPLACE FUNCTION openregia_changed() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE old_key jsonb; new_key jsonb;
BEGIN
	IF TG_OP = 'TRUNCATE' THEN
		INSERT INTO openregia_changes (tbl) VALUES (TG_TABLE_NAME);
		RETURN NULL;
	END IF;
	IF TG_OP <> 'INSERT' THEN SELECT jsonb_object_agg(k, to_jsonb(OLD) -> k) INTO old_key FROM unnest(TG_ARGV) k; END IF;
	IF TG_OP <> 'DELETE' THEN SELECT jsonb_object_agg(k, to_jsonb(NEW) -> k) INTO new_key FROM unnest(TG_ARGV) k; END IF;
	IF old_key IS NOT NULL THEN INSERT INTO openregia_changes (tbl, key) VALUES (TG_TABLE_NAME, old_key); END IF;
	IF new_key IS NOT NULL AND new_key IS DISTINCT FROM old_key THEN INSERT INTO openregia_changes (tbl, key) VALUES (TG_TABLE_NAME, new_key); END IF;
	RETURN NULL;
END $f$`

const forgetMoments = `DROP FUNCTION IF EXISTS public.openregia_changed() CASCADE; DROP TABLE IF EXISTS public.openregia_changes, public.openregia_sent;`

type keyedTable struct {
	Name string
	Keys []string
}

// keyedTables are the tables of the program, with the columns of their keys.
func keyedTables(db *gorm.DB) (out []keyedTable, err error) {
	rows, err := db.Raw(`SELECT c.relname, (SELECT json_agg(a.attname ORDER BY a.attnum) FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey) WHERE i.indrelid = c.oid AND i.indisprimary)::text
		FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace AND c.relname NOT LIKE 'openregia\_%' ORDER BY 1`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t keyedTable
		var keys sql.NullString
		if err := rows.Scan(&t.Name, &keys); err != nil {
			return nil, err
		}
		if keys.Valid && !slices.Contains(notCopied, t.Name) {
			if err := json.Unmarshal([]byte(keys.String), &t.Keys); err != nil {
				return nil, err
			}
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func quoteName(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func (a *App) startNotes() error {
	return a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(momentsFunction).Error; err != nil {
			return err
		}
		l, err := keyedTables(tx)
		if err != nil {
			return err
		}
		for _, t := range l {
			var keys []string
			for _, k := range t.Keys {
				keys = append(keys, "'"+strings.ReplaceAll(k, "'", "''")+"'")
			}
			n := quoteName(t.Name)
			for _, q := range []string{
				"DROP TRIGGER IF EXISTS openregia_changed ON " + n,
				"DROP TRIGGER IF EXISTS openregia_emptied ON " + n,
				"CREATE TRIGGER openregia_changed AFTER INSERT OR UPDATE OR DELETE ON " + n + " FOR EACH ROW EXECUTE FUNCTION openregia_changed(" + strings.Join(keys, ", ") + ")",
				"CREATE TRIGGER openregia_emptied AFTER TRUNCATE ON " + n + " FOR EACH STATEMENT EXECUTE FUNCTION openregia_changed()",
			} {
				if err := tx.Exec(q).Error; err != nil {
					return err
				}
			}
		}
		return tx.Exec(`INSERT INTO openregia_sent SELECT 0 WHERE NOT EXISTS (SELECT 1 FROM openregia_sent)`).Error
	})
}

func (a *App) stopNotes() error {
	var n int64
	a.DB.Raw(`SELECT count(*) FROM pg_proc WHERE proname = 'openregia_changed'`).Scan(&n)
	if n > 0 {
		if err := a.DB.Exec(forgetMoments).Error; err != nil {
			return err
		}
	}
	return os.RemoveAll(a.momentsPath())
}

// shape tells one version of the tables from another: changes made on one cannot be written on the other.
func (a *App) shape() (string, error) {
	var s string
	err := a.DB.Raw(`SELECT coalesce(string_agg(table_name || '.' || column_name || ' ' || udt_name, ',' ORDER BY table_name, column_name), '') FROM information_schema.columns WHERE table_schema = 'public' AND table_name NOT LIKE 'openregia\_%'`).Row().Scan(&s)
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:]), err
}

// ---------------------------------------------------------------- writing

// writeChanges writes a file with what has changed, and the daily copy when it is time. With m.mu held.
func (a *App) writeChanges(all bool) error {
	m := &a.moments
	s := a.Settings()
	if !m.on {
		if err := a.startNotes(); err != nil {
			return err
		}
		m.on, m.begun = true, true
	}
	store := s.BackupContinuousStorage
	if store == 0 {
		var l model.StorageLocation
		if a.DB.Where("type = ?", model.StoreBackup).Order("id").First(&l).Error != nil {
			return i18n.Err("no_storage_for_backups")
		}
		store = l.ID
	}
	if m.line == nil {
		if err := a.resumeLine(store); err != nil {
			return err
		}
	}
	if m.line.Chain != "" && m.line.Storage == store {
		emptied, err := a.writePiece()
		if err != nil {
			return err
		}
		if !emptied && (all || !a.copyDue()) {
			return nil
		}
	}
	return a.writeCopy(store)
}

// resumeLine goes on from where the program stopped, if the database is still the same.
func (a *App) resumeLine(store uint) error {
	m := &a.moments
	shape, err := a.shape()
	if err != nil {
		return err
	}
	server := a.Settings().BackupContinuousID
	if server == "" {
		server = strings.ToLower(HashToken(Token(12)))[:12]
		if err := a.UpdateSettings(func(s *Settings) error { s.BackupContinuousID = server; return nil }); err != nil {
			return err
		}
	}
	m.line = &momentLine{Server: server, Storage: store, Schema: shape}
	var l momentLine
	b, err := os.ReadFile(a.momentsPath("line.json"))
	if err != nil || json.Unmarshal(b, &l) != nil {
		return nil
	}
	var n int64
	if err := a.DB.Raw(`SELECT n FROM openregia_sent`).Row().Scan(&n); err != nil {
		return err
	}
	if l.Schema != shape || l.Server != server || n != l.Number && n != l.Number+1 {
		slog.Info("the continuous backup starts again from a new copy")
		return os.RemoveAll(a.momentsPath())
	}
	for _, c := range []string{l.Before, l.Chain} { // a file whose notes are still there: it is about to be made again
		if c == "" {
			continue
		}
		files, _ := os.ReadDir(a.momentsPath(c))
		for _, f := range files {
			if k, _, ok := pieceName(f.Name()); ok && k > n || strings.HasSuffix(f.Name(), ".tmp") {
				_ = os.Remove(a.momentsPath(c, f.Name()))
			}
		}
	}
	l.Number = n
	m.line = &l
	return nil
}

// copyDue tells whether it is time for a new daily copy: at the hour of the backups, if something has changed.
func (a *App) copyDue() bool {
	l, s, now := a.moments.line, a.Settings(), time.Now()
	begun, err := time.Parse(momentStamp, l.Chain)
	if err != nil {
		return true
	}
	due := time.Date(now.Year(), now.Month(), now.Day(), s.BackupTime/100, s.BackupTime%100, 0, 0, now.Location())
	return l.Rows > 0 && !now.Before(due) && begun.Before(due)
}

// writeCopy starts a new line from a whole copy of the data.
func (a *App) writeCopy(store uint) error {
	if !backupMu.TryLock() {
		return nil // the backup of the day is being made: at the next round
	}
	defer backupMu.Unlock()
	l := a.moments.line
	began := time.Now()
	_, tmp, err := a.archive(false, a.Settings().BackupEncrypt)
	if err != nil {
		return err
	}
	chain := time.Now().UTC().Format(momentStamp) // the changes made in the meantime are still among the notes
	if err := os.MkdirAll(a.momentsPath(chain), 0o700); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Rename(tmp, a.momentsPath(chain, momentsBase+a.momentsEnd())); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if l.Storage != store { // the other storage keeps what it has
		l.Storage, l.Before, l.Safe = store, "", false
	} else if l.Safe {
		l.Before = l.Chain
	} else if l.Chain != "" {
		_ = os.RemoveAll(a.momentsPath(l.Chain))
	}
	l.Chain, l.Safe, l.Rows, l.Files = chain, false, 0, began
	return a.saveLine()
}

func (a *App) momentsEnd() string {
	if a.Settings().BackupEncrypt {
		return backupEnd + ".age"
	}
	return backupEnd
}

// change is a row that is not as it was: with nothing in Row, it is gone.
type change struct {
	Table string          `json:"t"`
	Key   json.RawMessage `json:"k"`
	Row   json.RawMessage `json:"r,omitempty"`
}

// writePiece writes the rows that have changed since the last time. emptied: a whole table is gone, and it takes a new copy.
func (a *App) writePiece() (emptied bool, err error) {
	l := a.moments.line
	var some bool
	if err := a.DB.Raw(`SELECT EXISTS (SELECT 1 FROM openregia_changes)`).Row().Scan(&some); err != nil || !some {
		return false, err
	}
	walked := time.Now()
	tmp := a.Path("tmp", Token(8)+backupEnd)
	defer os.Remove(tmp)
	rows := 0
	name := ""
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		got, err := tx.Raw(`WITH gone AS (DELETE FROM openregia_changes RETURNING tbl, key) SELECT DISTINCT tbl, key::text FROM gone ORDER BY tbl`).Rows()
		if err != nil {
			return err
		}
		keys := map[string][]string{}
		for got.Next() {
			var t string
			var k sql.NullString
			if err := got.Scan(&t, &k); err != nil {
				return errors.Join(err, got.Close())
			}
			if !k.Valid {
				emptied = true
				continue
			}
			keys[t] = append(keys[t], k.String)
			rows++
		}
		if err := errors.Join(got.Err(), got.Close()); err != nil || rows == 0 {
			return err
		}
		var at time.Time
		if err := tx.Raw(`SELECT now()`).Row().Scan(&at); err != nil {
			return err
		}
		var number int64
		if err := tx.Raw(`UPDATE openregia_sent SET n = n + 1 RETURNING n`).Row().Scan(&number); err != nil {
			return err
		}
		tables, err := keyedTables(tx)
		if err != nil {
			return err
		}
		if err := a.pack(tmp, func(tw *tar.Writer) error {
			var b bytes.Buffer
			for _, t := range tables {
				if err := rowsNow(tx, t, keys[t.Name], &b); err != nil {
					return err
				}
			}
			if err := tw.WriteHeader(&tar.Header{Name: "changes.jsonl", Mode: 0o600, Size: int64(b.Len()), ModTime: at}); err != nil {
				return err
			}
			if _, err := tw.Write(b.Bytes()); err != nil {
				return err
			}
			return a.newFiles(tw, l.Files)
		}); err != nil {
			return err
		}
		name = fmt.Sprintf("%010d_%s%s", number, at.UTC().Format(momentStamp), a.momentsEnd())
		for _, c := range []string{l.Before, l.Chain} { // on the disk before the notes go
			if c == "" {
				continue
			}
			if err := spool(tmp, a.momentsPath(c, name)); err != nil {
				return err
			}
		}
		l.Number = number
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil || rows == 0 {
		return emptied, err
	}
	l.Rows += rows
	l.Files = walked.Add(-2 * time.Second)
	return emptied, a.saveLine()
}

// spool copies a file so that it is there whole, or not at all.
func spool(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(to+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return errors.Join(err, os.Remove(to+".tmp"))
	}
	return os.Rename(to+".tmp", to)
}

// rowsNow writes some rows of a table as they are now.
func rowsNow(tx *gorm.DB, t keyedTable, keys []string, to *bytes.Buffer) error {
	enc := json.NewEncoder(to)
	enc.SetEscapeHTML(false)
	n := quoteName(t.Name)
	var on []string
	for _, k := range t.Keys {
		on = append(on, "x."+quoteName(k)+" = p."+quoteName(k))
	}
	for some := range slices.Chunk(keys, momentsBatch) {
		list, err := json.Marshal(some)
		if err != nil {
			return err
		}
		rows, err := tx.Raw(`SELECT k.key, to_jsonb(x)::text FROM jsonb_array_elements_text(?::jsonb) k(key) CROSS JOIN LATERAL jsonb_populate_record(NULL::public.`+n+`, k.key::jsonb) p LEFT JOIN public.`+n+` x ON `+strings.Join(on, " AND "), string(list)).Rows()
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var r sql.NullString
			if err := rows.Scan(&k, &r); err != nil {
				return errors.Join(err, rows.Close())
			}
			c := change{Table: t.Name, Key: json.RawMessage(k)}
			if r.Valid {
				c.Row = json.RawMessage(r.String)
			}
			if err := enc.Encode(c); err != nil {
				return errors.Join(err, rows.Close())
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	return nil
}

// newFiles adds the pictures changed since a moment.
func (a *App) newFiles(tw *tar.Writer, since time.Time) error {
	for _, d := range alwaysKept {
		err := filepath.WalkDir(a.Path(d), func(p string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
				return nil
			}
			fi, err := e.Info()
			if err != nil || fi.ModTime().Before(since) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil // it was replaced right now: its change is on its way
			}
			rel, _ := filepath.Rel(a.Cfg.DataDir, p)
			if err := tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(rel), Mode: 0o644, Size: int64(len(b)), ModTime: fi.ModTime()}); err != nil {
				return err
			}
			_, err = tw.Write(b)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// pack writes an archive, encrypted if the backups are.
func (a *App) pack(file string, fill func(*tar.Writer) error) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var out io.WriteCloser = keepOpen{f}
	if a.Settings().BackupEncrypt {
		if out, err = a.Keys.Encrypt(f, a.ways()...); err != nil {
			return errors.Join(err, f.Close())
		}
	}
	gz, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
	if err != nil {
		return errors.Join(err, f.Close())
	}
	tw := tar.NewWriter(gz)
	err = fill(tw)
	for _, c := range []io.Closer{tw, gz, out, f} {
		if e := c.Close(); err == nil {
			err = e
		}
	}
	return err
}

// ---------------------------------------------------------------- sending

// sendChanges takes to the storage the files that are waiting, the oldest first. With m.mu held.
func (a *App) sendChanges() error {
	l := a.moments.line
	d, err := a.Driver(l.Storage)
	if err != nil {
		return err
	}
	send := func(chain string) error {
		files, _ := os.ReadDir(a.momentsPath(chain))
		slices.SortFunc(files, func(x, y os.DirEntry) int { // the copy first: without it the rest is worth nothing
			return cmp.Or(-cmp.Compare(b2i(isBase(x.Name())), b2i(isBase(y.Name()))), strings.Compare(x.Name(), y.Name()))
		})
		for _, f := range files {
			if strings.HasSuffix(f.Name(), ".tmp") {
				continue
			}
			p := a.momentsPath(chain, f.Name())
			if err := d.Put(path.Join(momentsDir, l.Server, chain, f.Name()), p); err != nil {
				return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
			}
			_ = os.Remove(p)
			if _, at, ok := pieceName(f.Name()); ok {
				l.Sent = at
			}
		}
		return nil
	}
	if l.Before != "" {
		if err := send(l.Before); err != nil {
			return err
		}
	}
	if err := send(l.Chain); err != nil {
		return err
	}
	if l.Safe {
		return nil
	}
	if l.Before != "" {
		_ = os.RemoveAll(a.momentsPath(l.Before))
	}
	l.Safe, l.Before = true, ""
	if l.Sent.IsZero() {
		l.Sent, _ = time.Parse(momentStamp, l.Chain)
	}
	if err := a.saveLine(); err != nil {
		return err
	}
	a.forgetOld(d, l.Server)
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isBase(name string) bool { return strings.HasPrefix(name, momentsBase+".") }

var pieceShape = regexp.MustCompile(`^(\d{10})_(\d{8}T\d{6}Z)\.tar\.gz(\.age)?$`)

func pieceName(name string) (number int64, at time.Time, ok bool) {
	m := pieceShape.FindStringSubmatch(name)
	if m == nil {
		return 0, at, false
	}
	number, _ = strconv.ParseInt(m[1], 10, 64)
	at, err := time.Parse(momentStamp, m[2])
	return number, at, err == nil
}

// forgetOld deletes the lines that nobody can ask for anymore.
func (a *App) forgetOld(d storage.Driver, server string) {
	days := max(a.Settings().BackupContinuousDays, 1)
	old := time.Now().AddDate(0, 0, -days)
	l, err := chains(d, server)
	if err != nil {
		return
	}
	for i := range l {
		if i+1 < len(l) && l[i+1].at.Before(old) { // what came later goes back far enough
			if err := d.Delete(path.Join(momentsDir, server, l[i].name)); err != nil {
				slog.Warn("an old piece of the continuous backup is still there", "err", err)
				return
			}
		}
	}
}

type chain struct {
	name string
	at   time.Time
}

func chains(d storage.Driver, server string) ([]chain, error) {
	l, err := d.List(path.Join(momentsDir, server))
	if err != nil {
		return nil, err
	}
	var out []chain
	for _, i := range l {
		if at, err := time.Parse(momentStamp, path.Base(i.Path)); err == nil && i.Dir {
			out = append(out, chain{path.Base(i.Path), at})
		}
	}
	slices.SortFunc(out, func(x, y chain) int { return x.at.Compare(y.at) })
	return out, nil
}

// ---------------------------------------------------------------- going back

// Timeline is what a storage has of a server.
type Timeline struct {
	Server    string    `json:"server"`
	Mine      bool      `json:"mine"`
	Encrypted bool      `json:"encrypted"`
	Spans     []Between `json:"spans"`
}

type Between struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Timelines tells what moments a storage can give back.
func (a *App) Timelines(storageID uint) ([]Timeline, error) {
	d, err := a.Driver(storageID)
	if err != nil {
		return nil, err
	}
	out := []Timeline{}
	servers, err := d.List(momentsDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return out, err
	}
	mine := a.Settings().BackupContinuousID
	for _, s := range servers {
		if !s.Dir {
			continue
		}
		t := Timeline{Server: path.Base(s.Path), Mine: path.Base(s.Path) == mine}
		l, err := chains(d, t.Server)
		if err != nil {
			return nil, err
		}
		for _, c := range l {
			base, pieces, err := pieces(d, t.Server, c.name)
			if err != nil {
				return nil, err
			}
			if base == "" {
				continue
			}
			b := Between{c.at, c.at}
			if len(pieces) > 0 {
				b.To = pieces[len(pieces)-1].at
			}
			t.Encrypted = strings.HasSuffix(base, ".age")
			if n := len(t.Spans); n > 0 && !c.at.After(t.Spans[n-1].To.Add(2*momentsEvery)) {
				t.Spans[n-1].To = b.To
			} else {
				t.Spans = append(t.Spans, b)
			}
		}
		if len(t.Spans) > 0 {
			out = append(out, t)
		}
	}
	if st := a.MomentsState(); st != nil && st.Sent != nil { // nothing has changed since: it is as good as now
		for i := range out {
			if s := out[i].Spans; out[i].Mine && st.Sent.After(s[len(s)-1].To) {
				s[len(s)-1].To = *st.Sent
			}
		}
	}
	slices.SortFunc(out, func(x, y Timeline) int { return cmp.Compare(b2i(y.Mine), b2i(x.Mine)) })
	return out, nil
}

type piece struct {
	path   string
	number int64
	at     time.Time
}

func pieces(d storage.Driver, server, chain string) (base string, out []piece, err error) {
	l, err := d.List(path.Join(momentsDir, server, chain))
	if err != nil {
		return "", nil, err
	}
	for _, i := range l {
		if n, at, ok := pieceName(path.Base(i.Path)); ok {
			out = append(out, piece{i.Path, n, at})
		} else if isBase(path.Base(i.Path)) && !strings.HasSuffix(i.Path, ".tmp") {
			base = i.Path
		}
	}
	slices.SortFunc(out, func(x, y piece) int { return cmp.Compare(x.number, y.number) })
	return base, out, nil
}

// Back is what somebody wants back.
type Back struct {
	Storage uint      `json:"storage"`
	Server  string    `json:"server"`
	At      time.Time `json:"at"`
	Code    string    `json:"code"` // for the ones made by another server
	File    bool      `json:"file"` // only a backup file, without touching anything

	Who *model.User `json:"-"`
}

var serverShape = regexp.MustCompile(`^[a-z0-9]{12}$`)

// goingBack shows how far it has gone.
func (a *App) goingBack(done, total int) {
	a.moments.going.Store(&MomentsWork{Step: "reading", Done: done, Total: total})
}

// momentFile puts together an ordinary backup with everything as it was at a moment.
func (a *App) momentFile(ctx context.Context, w Back, to string, encrypt bool, work func(done, total int)) (got time.Time, err error) {
	if !serverShape.MatchString(w.Server) {
		return got, i18n.Err("there_is_nothing_that_old")
	}
	d, err := a.Driver(w.Storage)
	if err != nil {
		return got, err
	}
	l, err := chains(d, w.Server)
	if err != nil {
		return got, err
	}
	var base string
	var list []piece
	for _, c := range slices.Backward(l) {
		if c.at.After(w.At) {
			continue
		}
		if base, list, err = pieces(d, w.Server, c.name); err != nil {
			return got, err
		}
		if base != "" {
			got = c.at
			break
		}
	}
	if base == "" {
		return got, i18n.Err("there_is_nothing_that_old")
	}
	list = slices.DeleteFunc(list, func(p piece) bool { return p.at.After(w.At) })
	if len(list) > 0 {
		got = list[len(list)-1].at
	}
	total := len(list) + 1
	work(0, total)
	keys := vault.NewOpener(a.Keys.Keys(), w.Code)
	last := map[string]string{} // a row that has changed many times counts once
	each := func(in io.Reader, tw *tar.Writer) error {
		r, err := openPiece(in, keys)
		if err != nil {
			return err
		}
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return i18n.Err("this_backup_is_damaged", "error", err)
			}
			if h.Name != "changes.jsonl" {
				if err := tw.WriteHeader(h); err != nil {
					return err
				}
				if _, err := io.CopyN(tw, tr, h.Size); err != nil {
					return err
				}
				continue
			}
			lines := bufio.NewReader(tr)
			for {
				b, err := lines.ReadString('\n')
				if b != "" {
					var c change
					if err := json.Unmarshal([]byte(b), &c); err != nil {
						return i18n.Err("this_backup_is_damaged", "error", err)
					}
					last[c.Table+" "+string(c.Key)] = b
				}
				if err == io.EOF {
					break
				}
				if err != nil {
					return i18n.Err("this_backup_is_damaged", "error", err)
				}
			}
		}
	}
	pack := a.pack
	if !encrypt {
		pack = packPlain
	}
	err = pack(to, func(tw *tar.Writer) error {
		in, err := d.Open(base)
		if err != nil {
			return err
		}
		err = each(in, tw)
		in.Close()
		if err != nil {
			return err
		}
		work(1, total)
		done := 1
		for some := range slices.Chunk(list, 16) { // a day has more than a thousand: a few at a time
			got := make([][]byte, len(some))
			errs := make([]error, len(some))
			var wg sync.WaitGroup
			for i, p := range some {
				wg.Go(func() { got[i], errs[i] = readAll(d, p.path) })
			}
			wg.Wait()
			for i := range some {
				if errs[i] == nil {
					errs[i] = each(bytes.NewReader(got[i]), tw)
				}
				if errs[i] != nil {
					return errs[i]
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			done += len(some)
			work(done, total)
		}
		n := 0
		for _, b := range last {
			n += len(b)
		}
		if err := tw.WriteHeader(&tar.Header{Name: "changes.jsonl", Mode: 0o600, Size: int64(n), ModTime: got}); err != nil {
			return err
		}
		for _, b := range last {
			if _, err := io.WriteString(tw, b); err != nil {
				return err
			}
		}
		return nil
	})
	return got, err
}

func packPlain(file string, fill func(*tar.Writer) error) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	err = fill(tw)
	for _, c := range []io.Closer{tw, gz, f} {
		if e := c.Close(); err == nil {
			err = e
		}
	}
	return err
}

func readAll(d storage.Driver, p string) ([]byte, error) {
	in, err := d.Open(p)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	return io.ReadAll(in)
}

func openPiece(in io.Reader, keys *vault.Opener) (io.Reader, error) {
	b := bufio.NewReader(in)
	start, _ := b.Peek(64)
	var r io.Reader = b
	if vault.Encrypted(start) {
		var err error
		if r, err = keys.Open(b); err != nil {
			return nil, err
		}
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, i18n.Err("this_backup_is_damaged", "error", err)
	}
	return gz, nil
}

// claim lets one return to a moment begin at a time. Once everything is back the program is about to start again: it is not the
// moment for another one.
func (m *Moments) claim() bool {
	g := m.going.Load()
	if g != nil && (g.Step == "reading" || g.Step == "writing" || g.Step == "done" && g.File == "") {
		return false
	}
	return m.going.CompareAndSwap(g, &MomentsWork{Step: "reading"})
}

// GoBack brings everything back to a moment, or only writes a backup of it. It works on its own: see MomentsWork.
func (a *App) GoBack(w Back) error {
	if !a.moments.claim() {
		return i18n.Err("a_backup_is_already_running")
	}
	go func() {
		defer caught("moments")
		got, file, err := a.goBack(w)
		x := &MomentsWork{Step: "done", Got: &got, File: file}
		if err != nil {
			x = &MomentsWork{Step: "failed", Error: i18n.Pack(err), Wrong: errors.Is(err, vault.ErrWrong)}
			if x.Wrong {
				x.Error = i18n.Pack(i18n.Err("this_backup_opens_with_another_key"))
			}
			slog.Error("going back to a moment failed", "err", err)
		}
		a.moments.going.Store(x)
		if err == nil && !w.File {
			slog.Info("everything is back as it was: starting again", "moment", got)
			time.Sleep(1500 * time.Millisecond) // whoever is waiting hears about it
			close(a.moments.again)
		}
	}()
	return nil
}

// RestoreMoment brings everything back to a moment while the server is off. It looks in the storage of the continuous backup, or
// in any other for backups.
func RestoreMoment(cfg Config, at time.Time, who *Asker) (got time.Time, err error) {
	a, err := Attach(cfg)
	if err != nil {
		return got, err
	}
	var stores []uint
	a.DB.Model(&model.StorageLocation{}).Where("type = ?", model.StoreBackup).Order("id").Pluck("id", &stores)
	if n := a.Settings().BackupContinuousStorage; n != 0 {
		stores = append([]uint{n}, stores...)
	}
	err = i18n.Err("there_is_nothing_that_old")
	tmp := a.Path("tmp", Token(8)+backupEnd)
	if e := os.MkdirAll(a.Path("tmp"), 0o755); e != nil {
		return got, e
	}
	defer os.Remove(tmp)
	for _, id := range stores {
		l, e := a.Timelines(id)
		if e != nil {
			err = e
			continue
		}
		for _, t := range l {
			w := Back{Storage: id, Server: t.Server, At: at, Code: who.Typed}
			for {
				if got, err = a.momentFile(a.ctx, w, tmp, false, a.goingBack); !errors.Is(err, vault.ErrWrong) || who.Ask == nil {
					break
				}
				if w.Code = who.Ask(); w.Code == "" {
					break
				}
				who.Typed = w.Code
			}
			if err == nil {
				return got, Restore(cfg, tmp, &Asker{})
			}
		}
	}
	return got, err
}

func (a *App) goBack(w Back) (got time.Time, file string, err error) {
	m := &a.moments
	m.mu.Lock()
	defer m.mu.Unlock()
	s := *a.Settings()
	if s.BackupContinuous && !a.Passive() { // up to this instant, to be able to come back here too
		if err := a.writeChanges(true); err != nil {
			return got, "", err
		}
		if err := a.sendChanges(); err != nil {
			return got, "", err
		}
	}
	tmp := a.Path("tmp", Token(8)+backupEnd)
	defer os.Remove(tmp)
	encrypt := w.File && s.BackupEncrypt
	if got, err = a.momentFile(a.ctx, w, tmp, encrypt, a.goingBack); err != nil {
		return got, "", err
	}
	if w.File {
		d, err := a.Driver(w.Storage)
		if err != nil {
			return got, "", err
		}
		name := backupPrefix + "data-" + got.Local().Format("2006-01-02_15-04-05") + backupEnd
		if encrypt {
			name += ".age"
		}
		return got, name, d.Put(name, tmp)
	}
	if err := checkBackup(a.Cfg, tmp, &Asker{}); err != nil {
		return got, "", err
	}
	m.going.Store(&MomentsWork{Step: "writing"})
	a.stopEngines()
	var stores []model.StorageLocation // how to reach the storages is of today
	a.DB.Where("type = ?", model.StoreBackup).Find(&stores)
	if err := a.restoreLive(tmp); err != nil {
		a.autostart()
		return got, "", err
	}
	m.on, m.line = false, nil
	// The program starts again after this, and does what a new version would: here goes only what must not go back in time.
	for _, l := range stores {
		if err := a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&l).Error; err != nil {
			slog.Warn("a storage of today did not come along", "name", l.Name, "err", err)
		}
	}
	if err := a.UpdateSettings(func(n *Settings) error {
		n.BackupContinuous, n.BackupContinuousStorage, n.BackupContinuousDays = s.BackupContinuous, s.BackupContinuousStorage, s.BackupContinuousDays
		n.BackupContinuousID = cmp.Or(s.BackupContinuousID, n.BackupContinuousID)
		return nil
	}); err != nil {
		slog.Warn("the settings of the continuous backup are the ones of then", "err", err)
	}
	if w.Code != "" && a.Sealed() {
		if err := a.Unlock(w.Code); err != nil {
			slog.Warn("the secrets are still locked", "err", err)
		}
	}
	a.Audit(w.Who, "go_back", "backup", "", got.Local().Format("2006-01-02 15:04:05"), 0, nil) // the note taken before went back too
	return got, "", nil
}

// ---------------------------------------------------------------- writing the changes back

const applyMoments = `
DO $f$
DECLARE t text; same text; x record;
BEGIN
	CREATE TEMP TABLE links ON COMMIT DROP AS SELECT conrelid::regclass::text AS tbl, conname, pg_get_constraintdef(oid) AS def FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace;
	FOR x IN SELECT * FROM links LOOP EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', x.tbl, x.conname); END LOOP;
	FOR t IN SELECT DISTINCT tbl FROM back LOOP
		SELECT string_agg(format('x.%1$I = p.%1$I', a.attname), ' AND ') INTO same FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey)
			WHERE i.indrelid = to_regclass(format('public.%I', t)) AND i.indisprimary;
		CONTINUE WHEN same IS NULL;
		EXECUTE format('DELETE FROM public.%1$I x USING back b, LATERAL jsonb_populate_record(NULL::public.%1$I, b.key) p WHERE b.tbl = %2$L AND ', t, t) || same;
		EXECUTE format('INSERT INTO public.%1$I SELECT p.* FROM back b, LATERAL jsonb_populate_record(NULL::public.%1$I, b.row) p WHERE b.tbl = %2$L AND b.row IS NOT NULL', t, t);
	END LOOP;
	FOR x IN SELECT * FROM links LOOP EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I %s', x.tbl, x.conname, x.def); END LOOP;
	FOR x IN SELECT c.table_name AS tbl, c.column_name AS col, pg_get_serial_sequence(format('public.%I', c.table_name), c.column_name) AS seq FROM information_schema.columns c
		JOIN information_schema.tables i USING (table_schema, table_name) WHERE c.table_schema = 'public' AND i.table_type = 'BASE TABLE' AND c.column_default LIKE 'nextval(%' LOOP
		CONTINUE WHEN x.seq IS NULL;
		EXECUTE format('SELECT setval(%L, GREATEST((SELECT coalesce(max(%I), 0) + 1 FROM public.%I), (SELECT last_value FROM %s)), false)', x.seq, x.col, x.tbl, x.seq);
	END LOOP;
END $f$`

// applyChanges writes on a database just restored the changes that came after the copy.
func applyChanges(cfg Config, file string) error {
	at, err := pgxConfig(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	db := stdlib.OpenDB(*at)
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if file == "" { // an ordinary backup: only the notes of then are in the way
		if _, err := tx.Exec(forgetMoments); err != nil {
			return err
		}
		return tx.Commit()
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := tx.Exec(forgetMoments + `CREATE TEMP TABLE back (tbl text, key jsonb, row jsonb) ON COMMIT DROP`); err != nil {
		return err
	}
	lines := bufio.NewReader(f)
	var some []json.RawMessage
	size := 0
	put := func() error {
		if len(some) == 0 {
			return nil
		}
		b, err := json.Marshal(some)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO back SELECT x->>'t', x->'k', nullif(x->'r', 'null') FROM jsonb_array_elements($1::jsonb) x`, string(b))
		some, size = some[:0], 0
		return err
	}
	for {
		b, err := lines.ReadBytes('\n')
		if len(b) > 0 {
			some = append(some, b)
			if size += len(b); size > 4<<20 || len(some) >= momentsBatch {
				if err := put(); err != nil {
					return err
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if err := put(); err != nil {
		return err
	}
	if _, err := tx.Exec(applyMoments); err != nil {
		return err
	}
	return tx.Commit()
}
