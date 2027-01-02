package core

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// The secrets of the radio are sealed with a key that lives in a file, away from the database: see the package vault.
// Here is what the database knows about that key, and what people can do with it.

const keysRow = "vault"

// keyInfo is what is written about a key: its number, and its closed copies.
type keyInfo struct {
	ID   string           `json:"id"`
	Made time.Time        `json:"made"`
	Ways map[string]*lent `json:"ways,omitempty"` // vault.Code, vault.Password
}

// lent is a copy of the key, closed with a code or a password.
type lent struct {
	*vault.Box
	Made   time.Time `json:"made"`
	Opener string    `json:"opener"` // sealed with the key itself: a backup needs it
}

type keyring struct {
	*vault.Vault
	mu     sync.Mutex  // one change at a time
	locked atomic.Bool // something needs a key that is not here
}

const openerPlace = "vault.opener"

// rowSecrets are the ones kept among the settings, which are not a table of their own.
var rowSecrets = map[string][]string{
	"settings": {"smtp_password", "turn_password", "secret"},
	"telegram": {"token"},
	"push":     {"private"},
}

func (a *App) keyInfos() []*keyInfo {
	var row model.SettingRow
	var d struct {
		Keys []*keyInfo `json:"keys"`
	}
	if a.DB.Where("key = ?", keysRow).Limit(1).Find(&row).RowsAffected > 0 {
		if err := json.Unmarshal(row.Value, &d); err != nil {
			slog.Error("what is known about the keys can't be read", "err", err)
		}
	}
	return d.Keys
}

func putRow(db *gorm.DB, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&model.SettingRow{Key: key, Value: b}).Error
}

func (a *App) saveKeyInfos(db *gorm.DB, l []*keyInfo) error {
	return putRow(db, keysRow, map[string]any{"keys": l})
}

// currentKey returns what is known about the key in use, adding it when it is new.
func (a *App) currentKey(l []*keyInfo) ([]*keyInfo, *keyInfo) {
	id := a.Keys.Current().ID
	for _, k := range l {
		if k.ID == id {
			return l, k
		}
	}
	k := &keyInfo{ID: id, Made: time.Now()}
	return append(l, k), k
}

// ---------------------------------------------------------------- the secrets in the database

type secretColumn struct {
	table, name string
	json        bool
}

func (c secretColumn) place() string { return c.table + "." + c.name }

// text is how to read it without passing from GORM.
func (c secretColumn) text() string {
	if c.json {
		return c.name + " #>> '{}'"
	}
	return c.name
}

// secretColumns finds them in the model: the fields with `serializer:secret`.
var secretColumns = sync.OnceValue(func() (out []secretColumn) {
	var cache sync.Map
	for _, m := range model.All() {
		s, err := schema.Parse(m, &cache, schema.NamingStrategy{})
		if err != nil {
			panic(err)
		}
		for _, f := range s.Fields {
			if f.TagSettings["SERIALIZER"] == vault.Serializer {
				out = append(out, secretColumn{s.Table, f.DBName, f.TagSettings["TYPE"] == "jsonb"})
			}
		}
	}
	return out
})

type sealedCell struct {
	ID uint
	V  string
}

// sealAll seals with the key in use everything that is still readable, or sealed with a key used before. It does nothing
// to what is in order, and leaves alone what is locked.
func (a *App) sealAll(tx *gorm.DB) error {
	id := a.Keys.Current().ID
	seal := func(place, old string) string {
		t, err := a.Keys.Open(place, old)
		if err != nil || t == "" || vault.KeyOf(old) == id || vault.Locked(t) {
			return old
		}
		return a.Keys.Seal(place, t)
	}
	for _, c := range secretColumns() {
		var cells []sealedCell
		if err := tx.Table(c.table).Select("id, " + c.text() + " AS v").Where("coalesce(" + c.text() + ", '') NOT IN ('', '{}', '[]')").Find(&cells).Error; err != nil {
			return err
		}
		for _, x := range cells {
			v := seal(c.place(), x.V)
			if v == x.V {
				continue
			}
			var put any = v
			if c.json {
				b, _ := json.Marshal(v)
				put = gorm.Expr("?::jsonb", string(b))
			}
			if err := tx.Table(c.table).Where("id = ? AND "+c.text()+" = ?", x.ID, x.V).Update(c.name, put).Error; err != nil { // somebody may have just changed it
				return err
			}
		}
	}
	for key, fields := range rowSecrets {
		var row model.SettingRow
		if tx.Where("key = ?", key).Limit(1).Find(&row).RowsAffected == 0 {
			continue
		}
		m, changed := map[string]json.RawMessage{}, false
		if err := json.Unmarshal(row.Value, &m); err != nil {
			return err
		}
		for _, f := range fields {
			var s string
			if json.Unmarshal(m[f], &s) != nil || s == "" {
				continue
			}
			if v := seal(key+"."+f, s); v != s {
				m[f], _ = json.Marshal(v)
				changed = true
			}
		}
		if changed {
			if err := putRow(tx, key, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// openKeys comes at the start: a new key becomes known, and whatever was readable gets sealed.
func (a *App) openKeys() error {
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		l, _ := a.currentKey(a.keyInfos())
		if err := a.saveKeyInfos(tx, l); err != nil {
			return err
		}
		return a.sealAll(tx)
	})
	if err != nil {
		return err
	}
	// The passwords between OpenRegia and its own Liquidsoap: nobody types them, so new ones will do.
	var l []model.Station
	a.DB.Find(&l)
	for _, s := range l {
		if vault.Locked(s.ApiSecret) || vault.Locked(s.HarborPass) {
			s.ApiSecret, s.HarborPass = Token(24), Token(18)
			if err := a.DB.Model(&s).Select("ApiSecret", "HarborPass").Updates(&s).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// LockedSecret is one that needs a key which is not here.
type LockedSecret struct {
	Kind    string `json:"kind"` // the table, or the row of the settings
	ID      uint   `json:"id"`
	Station uint   `json:"station_id"`
	Name    string `json:"name"`
}

// SomeLocked is LockedSecrets for who only wants to know whether there are any.
func (a *App) SomeLocked() bool { return a.Keys.locked.Load() }

func (a *App) lookForLocked() { a.Keys.locked.Store(len(a.LockedSecrets()) > 0) }

// lockable tells how to call what a locked secret belongs to, and what to do with it when the secret is given up.
var lockable = map[string]struct{ name, station, off string }{
	"live_videos":       {"name", "station_id", "is_enabled = false"},
	"bot_accounts":      {"kind", "station_id", "is_enabled = false"},
	"phone_lines":       {"number", "station_id", "is_enabled = false"},
	"gift_doors":        {"''", "station_id", ""},
	"webhooks":          {"name", "station_id", "is_enabled = false"},
	"relays":            {"display_name", "station_id", ""},
	"smart_homes":       {"address", "station_id", "is_enabled = false"},
	"deck_keys":         {"name", "station_id", ""},
	"storage_locations": {"name", "0", ""},
	"users":             {"email", "0", ""},
}

// LockedSecrets lists them. Empty, as it should be: everything opens.
func (a *App) LockedSecrets() []LockedSecret {
	out := []LockedSecret{}
	known := []string{}
	for _, k := range a.Keys.Keys() {
		known = append(known, k.ID)
	}
	for _, c := range secretColumns() {
		x, ok := lockable[c.table]
		if !ok {
			continue
		}
		var l []LockedSecret
		// Right after an older backup went back, some of these do not exist yet: nothing to say about that.
		a.DB.Session(&gorm.Session{Logger: logger.Discard}).Table(c.table).Select("id, "+x.station+" AS station, "+x.name+" AS name").
			Where(c.text()+" ~ '^enc1:[0-9a-f]{12}:' AND split_part("+c.text()+", ':', 2) NOT IN ?", known).Order("id").Find(&l)
		for _, s := range l {
			s.Kind = c.table
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	s := a.Settings()
	for what, v := range map[string]string{"smtp": s.SMTPPassword, "turn": s.TurnPassword, "telegram": a.TelegramBot().Token} {
		if vault.Locked(v) {
			out = append(out, LockedSecret{Kind: what})
		}
	}
	return out
}

// ---------------------------------------------------------------- what people do with the key

// KeyState is what the control panel shows.
type KeyState struct {
	ID         string         `json:"id"`
	Made       time.Time      `json:"made"`
	CodeAt     *time.Time     `json:"code_at"`
	PasswordAt *time.Time     `json:"password_at"`
	Locked     []LockedSecret `json:"locked"`
	Hint       string         `json:"hint"` // with which of the two the locked ones open
}

func (a *App) KeyState() *KeyState {
	l, k := a.currentKey(a.keyInfos())
	s := &KeyState{ID: k.ID, Made: k.Made, Locked: a.LockedSecrets()}
	if w := k.Ways[vault.Code]; w != nil {
		s.CodeAt = &w.Made
	}
	if w := k.Ways[vault.Password]; w != nil {
		s.PasswordAt = &w.Made
	}
	if len(s.Locked) > 0 {
		for _, k := range l {
			for way := range k.Ways {
				if a.hasKey(k.ID) || strings.Contains(s.Hint, way) {
					continue
				}
				s.Hint = strings.Trim(s.Hint+" "+way, " ")
			}
		}
	}
	return s
}

// Sealed tells whether the database comes from a server with another key, which left a way to open it.
func (a *App) Sealed() bool {
	for _, k := range a.keyInfos() {
		if len(k.Ways) > 0 && !a.hasKey(k.ID) {
			return true
		}
	}
	return false
}

func (a *App) hasKey(id string) bool {
	return slices.ContainsFunc(a.Keys.Keys(), func(k *vault.Key) bool { return k.ID == id })
}

// Recoverable tells whether something would open the key if its file were lost.
func (a *App) Recoverable() bool {
	_, k := a.currentKey(a.keyInfos())
	return len(k.Ways) > 0
}

func (a *App) lend(k *keyInfo, way, secret string) error {
	b, opener, ok := a.Keys.Current().Lend(way, secret)
	if !ok {
		return i18n.Err("the_recovery_code_isnt_right")
	}
	if k.Ways == nil {
		k.Ways = map[string]*lent{}
	}
	k.Ways[way] = &lent{Box: b, Made: time.Now(), Opener: a.Keys.Seal(openerPlace, opener)}
	return nil
}

// NewRecoveryCode makes a code that opens the key, instead of the one before. It is shown once, and kept nowhere.
func (a *App) NewRecoveryCode() (string, error) {
	a.Keys.mu.Lock()
	defer a.Keys.mu.Unlock()
	l, k := a.currentKey(a.keyInfos())
	code := vault.NewCode()
	if err := a.lend(k, vault.Code, code); err != nil {
		return "", err
	}
	return code, a.saveKeyInfos(a.DB, l)
}

// SetBackupPassword chooses the password that opens the key. An empty one takes it away.
func (a *App) SetBackupPassword(p string) error {
	a.Keys.mu.Lock()
	defer a.Keys.mu.Unlock()
	l, k := a.currentKey(a.keyInfos())
	if p == "" {
		delete(k.Ways, vault.Password)
		if len(k.Ways) == 0 && a.Settings().BackupEncrypt {
			return i18n.Err("encrypted_backups_need_a_way")
		}
	} else if err := a.lend(k, vault.Password, p); err != nil {
		return err
	}
	return a.saveKeyInfos(a.DB, l)
}

// ChangeKey makes a new key and seals everything with it. The code before stops working for what is written from now on;
// the password goes on.
func (a *App) ChangeKey() (string, error) {
	a.Keys.mu.Lock()
	defer a.Keys.mu.Unlock()
	next, err := vault.NewKey()
	if err != nil {
		return "", err
	}
	l, k := a.currentKey(a.keyInfos())
	n := &keyInfo{ID: next.ID, Made: time.Now(), Ways: map[string]*lent{}}
	if w := k.Ways[vault.Password]; w != nil {
		o, err := a.Keys.Open(openerPlace, w.Opener)
		if err != nil {
			return "", err
		}
		n.Ways[vault.Password] = &lent{Box: next.Relend(vault.Password, w.Box, o), Made: w.Made, Opener: o}
	}
	// First the file, which goes on opening what the key before sealed: whatever happens next, nothing gets lost.
	if err := a.Keys.Use(next); err != nil {
		return "", err
	}
	for _, w := range n.Ways {
		w.Opener = a.Keys.Seal(openerPlace, w.Opener)
	}
	code := vault.NewCode()
	if err := a.lend(n, vault.Code, code); err != nil {
		return "", err
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		if err := a.saveKeyInfos(tx, append(l, n)); err != nil {
			return err
		}
		// How things were is sealed with the key of before.
		if err := tx.Exec(`DELETE FROM openregia_undo WHERE tbl NOT LIKE '@%'`).Error; err != nil {
			return err
		}
		return a.sealAll(tx)
	})
	return code, err
}

// Unlock opens what another key sealed, with its code, its password or its file.
func (a *App) Unlock(typed string) error {
	a.Keys.mu.Lock()
	defer a.Keys.mu.Unlock()
	typed = strings.TrimSpace(typed)
	l := a.keyInfos()
	k, err := vault.ParseKey(typed)
	for _, i := range l {
		for way, w := range i.Ways {
			if err != nil && !a.hasKey(i.ID) {
				k, err = w.Give(way, i.ID, typed)
			}
		}
	}
	if err != nil {
		return i18n.Err("this_doesnt_open_the_key")
	}
	// A server just installed takes the key of the one before, with the code people already have.
	if _, cur := a.currentKey(l); len(cur.Ways) == 0 {
		err = a.Keys.Use(k)
	} else {
		err = a.Keys.Add(k)
	}
	if err != nil {
		return err
	}
	if err := a.DB.Transaction(a.sealAll); err != nil {
		return err
	}
	return a.secretsChanged()
}

// GiveUp empties the secrets that nobody can open anymore, and turns off what needed them. People type them again.
func (a *App) GiveUp() error {
	a.Keys.mu.Lock()
	defer a.Keys.mu.Unlock()
	list := a.LockedSecrets()
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		for _, c := range secretColumns() {
			x, ok := lockable[c.table]
			if !ok {
				continue
			}
			for _, s := range list {
				if s.Kind != c.table {
					continue
				}
				set := c.name + " = CASE WHEN " + c.text() + " ~ '^enc1:' AND split_part(" + c.text() + ", ':', 2) <> ? THEN '" + map[bool]string{true: "{}"}[c.json] + "' ELSE " + c.name + " END"
				if x.off != "" {
					set += ", " + x.off
				}
				if err := tx.Exec("UPDATE "+c.table+" SET "+set+" WHERE id = ?", a.Keys.Current().ID, s.ID).Error; err != nil {
					return err
				}
			}
		}
		for key, fields := range rowSecrets {
			for _, f := range fields {
				if err := tx.Exec(`UPDATE setting_rows SET value = jsonb_set(value, ARRAY[?], '""') WHERE key = ? AND value->>? ~ '^enc1:' AND split_part(value->>?, ':', 2) <> ?`, f, key, f, f, a.Keys.Current().ID).Error; err != nil {
					return err
				}
			}
		}
		_, k := a.currentKey(a.keyInfos())
		return a.saveKeyInfos(tx, []*keyInfo{k})
	})
	if err != nil {
		return err
	}
	return a.secretsChanged()
}

// secretsChanged makes the parts that keep a secret at hand read it again.
func (a *App) secretsChanged() error {
	a.telegram.mu.Lock()
	a.telegram.read, a.telegram.bot = false, Bot{}
	if a.telegram.again != nil {
		close(a.telegram.again)
		a.telegram.again = nil
	}
	a.telegram.mu.Unlock()
	a.push.mu.Lock()
	a.push.priv = nil
	a.push.mu.Unlock()
	if err := a.loadSettings(); err != nil {
		return err
	}
	if a.Settings().Secret == "" {
		if err := a.UpdateSettings(func(s *Settings) error { s.Secret = Token(24); return nil }); err != nil {
			return err
		}
	}
	a.lookForLocked()
	for _, e := range a.Engines() {
		e.Reload()
		e.SyncVideo()
	}
	return nil
}

// ways are the other ones to open an encrypted backup.
func (a *App) ways() []vault.Way {
	var out []vault.Way
	_, k := a.currentKey(a.keyInfos())
	for kind, w := range k.Ways {
		o, err := a.Keys.Open(openerPlace, w.Opener)
		if err != nil || vault.Locked(o) {
			slog.Error("a way to open the backup is missing", "way", kind)
			continue
		}
		out = append(out, vault.Way{Kind: kind, Box: w.Box, Opener: o})
	}
	return out
}

// KeyFile is the file of the key, to keep a copy of it elsewhere.
func (a *App) KeyFile() []byte { return a.Keys.Current().File() }

// openKeyring opens the folder of the keys. If it is not there, as in an installation made by hand before 1.8, they stay in the
// data folder: never in a backup.
func openKeyring(cfg Config) (*keyring, error) {
	v, err := vault.Open(cfg.KeyDir)
	if errors.Is(err, os.ErrPermission) {
		return nil, i18n.Err("the_folder_of_the_key_cant", "folder", cfg.KeyDir)
	}
	if err != nil {
		return nil, err
	}
	if v.Made {
		slog.Info("a new key seals the secrets of this server: make a recovery code in System > Backups", "key", v.Current().ID)
	}
	// Up to now the key was in the data folder, and here comes a place of its own: it moves there.
	if old := filepath.Join(cfg.DataDir, "secret"); v.Made && old != cfg.KeyDir {
		if err := v.Bring(old); err != nil {
			return nil, err
		}
	}
	schema.RegisterSerializer(vault.Serializer, vault.Column{Vault: v})
	return &keyring{Vault: v}, nil
}
