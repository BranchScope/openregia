package core

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// Everything people change can be put back. The database itself keeps the rows as they were before and after: a trigger sees what
// a deletion takes away with it too, and the queries that no code here would remember to write down. It works only inside a
// change: a request of somebody who is signed in. The rest of the time it costs nothing.
//
// The files that get deleted wait in a bin: see bin.go.

// Change is what somebody does with one request.
type Change struct {
	ID     int64
	Access string // the permission it took

	wrote atomic.Bool  // something, maybe nothing that can be put back
	said  atomic.Bool  // it is in the activity log
	until atomic.Int64 // zero: the request is going on
	files atomic.Int64 // how many went to the bin

	mu sync.Mutex
	on gorm.ConnPool // the last transaction that knows about it
}

type changeKey struct{}

const (
	changeTail  = 30 * time.Second // what a request leaves running belongs to it, for a moment
	changeMost  = 100_000          // rows: beyond that it cannot be put back
	changesMost = 400_000          // of all of them
	changesDays = 30
)

var lastChange atomic.Int64

// WithChange begins one: what is written with this context is part of it.
func WithChange(ctx context.Context, access string) (context.Context, *Change) {
	c := &Change{Access: access}
	for {
		was := lastChange.Load()
		c.ID = max(time.Now().UnixMicro(), was+1)
		if lastChange.CompareAndSwap(was, c.ID) {
			return context.WithValue(ctx, changeKey{}, c), c
		}
	}
}

func changeOf(ctx context.Context) *Change {
	c, _ := ctx.Value(changeKey{}).(*Change)
	if c == nil || c.until.Load() != 0 && time.Now().UnixNano() > c.until.Load() {
		return nil
	}
	return c
}

// End is called when the request is over.
func (c *Change) End()        { c.until.Store(time.Now().Add(changeTail).UnixNano()) }
func (c *Change) Wrote() bool { return c.wrote.Load() }
func (c *Change) Said() bool  { return c.said.Load() }

// With is the same program, whose writes go with a context.
func (a *App) With(ctx context.Context) *App {
	return &App{appState: a.appState, DB: a.DB.WithContext(ctx)}
}

// In is the same program inside a transaction: nothing it writes is there until this one ends.
func (a *App) In(tx *gorm.DB) *App { return &App{appState: a.appState, DB: tx} }

func (a *App) change() *Change {
	if a.DB == nil || a.DB.Statement == nil || a.DB.Statement.Context == nil {
		return nil
	}
	return changeOf(a.DB.Statement.Context)
}

// tellChanges makes every transaction that writes say which change it belongs to.
func tellChanges(db *gorm.DB) error {
	tell := func(tx *gorm.DB) {
		c := changeOf(tx.Statement.Context)
		if c == nil || tx.Error != nil {
			return
		}
		if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
			return
		}
		c.mu.Lock()
		known := c.on == tx.Statement.ConnPool
		c.on = tx.Statement.ConnPool
		c.mu.Unlock()
		if known {
			return
		}
		c.wrote.Store(true)
		if _, err := tx.Statement.ConnPool.ExecContext(tx.Statement.Context, "SELECT set_config('openregia.change', $1, true)", strconv.FormatInt(c.ID, 10)); err != nil {
			_ = tx.AddError(err)
		}
	}
	ours := func(tx *gorm.DB) bool {
		if changeOf(tx.Statement.Context) == nil {
			return false
		}
		verb, _, _ := strings.Cut(strings.TrimSpace(tx.Statement.SQL.String()), " ")
		return slices.Contains([]string{"INSERT", "UPDATE", "DELETE", "WITH"}, strings.ToUpper(strings.TrimSpace(verb)))
	}
	const name = "openregia:change"
	return errors.Join(
		db.Callback().Create().After("gorm:begin_transaction").Before("gorm:before_create").Register(name, tell),
		db.Callback().Update().After("gorm:begin_transaction").Before("gorm:setup_reflect_value").Register(name, tell),
		db.Callback().Delete().After("gorm:begin_transaction").Before("gorm:before_delete").Register(name, tell),
		db.Callback().Raw().Before("gorm:raw").Register(name, func(tx *gorm.DB) {
			if ours(tx) {
				callbacks.BeginTransaction(tx)
				tell(tx)
			}
		}),
		db.Callback().Raw().After("gorm:raw").Register(name+"_end", func(tx *gorm.DB) { callbacks.CommitOrRollbackTransaction(tx) }),
	)
}

// undoTables are those of what people set up. For each one, the columns that the program writes by itself: they are not put back.
// Not here: what happened (who listened, what was played), what is happening (the queue), and what lets people in.
var undoTables = map[string][]string{
	"ad_sales": {"last"}, "alarms": nil, "announcements": nil, "archive_pieces": nil, "archive_items": {"state", "error", "of", "made", "path", "size", "length", "left_out", "made_at"}, "auditions": {"yes", "no"}, "automations": {"last_run", "last_error"}, "beds": nil, "board_items": {"reminded"}, "bot_accounts": {"session", "open"}, "bot_calls": {"asked"}, "bulletin_plans": nil,
	"campaigns": nil, "clips": nil, "clocks": nil, "computers": {"seen_at", "codec", "card", "system", "upload"}, "custom_fields": nil, "deck_keys": {"key", "hash", "used_at"}, "episodes": nil, "events": {"reminded_at", "went"}, "experiments": {"results"},
	"eyes": {"seen_at", "system", "state", "until", "deaf", "error", "own_hash"}, "feeds": {"key", "key_hash", "bare"}, "gift_doors": nil, "given_shows": {"listeners", "on_air", "seen_at", "page", "partner", "key", "hash"}, "goals": nil, "hls_streams": nil,
	"jingles": nil, "languages": {"key", "key_hash"}, "live_sessions": {"ended_at", "ending", "clean_path", "clean_size", "clean_way", "clean_state", "clean_error", "clean_first"}, "live_videos": nil, "match_steps": nil,
	"matches": {"key", "key_hash", "is_on", "score", "over_at", "session_id"}, "media": {"size", "mtime", "analyzed", "measured", "beats", "bpm", "music_key", "loudness", "true_peak", "auto_cue_in", "auto_cue_out", "has_video"},
	"media_details": {"how", "sure", "heard", "recording", "fields", "cover", "looked_at"}, "media_points": nil, "media_xrays": {"faults", "worst", "codec", "kbps", "lossless", "looked_at"}, "month_pages": nil, "month_posts": {"last", "key", "hash"},
	"month_sponsors": {"key", "hash"}, "mounts": nil, "music_sources": {"away"}, "news_items": nil, "newscasts": {"take", "last_at", "last_note", "reminded"}, "open_numbers": {"key", "hash"}, "pads": nil, "passages": nil, "memory_entries": {"words_at", "music", "music_in"}, "memory_people": {"person_yes", "person_no", "code"}, "memory_visits": nil,
	"past_marks":    {"media_id", "aired_at"},
	"past_mornings": {"last"}, "phone_lines": nil, "playlist_folders": nil, "playlist_media": {"shuffle_pos", "pending"}, "playlists": {"queue_reset_at", "season_on"}, "podcasts": nil, "posters": nil,
	"prepared_shows": {"state", "progress", "error", "changed", "made", "length", "media_id", "playlist_id", "aired_at"}, "quizzes": {"status", "opened_at", "closes_at", "closed_at", "winner_id", "passed"},
	"reels":  {"tracks", "rev", "changed", "updated_at", "state", "goal", "progress", "error", "length", "media_id", "podcast_id", "episode_id"}, // the desk has its own way back
	"relays": nil, "role_permissions": nil, "roles": nil, "rotation_dates": nil, "rundowns": nil, "schedule_items": nil,
	"serials": {"marks", "quiet", "length", "next", "at", "state", "error", "made", "mute", "made_at", "lead", "file_length", "file_id", "playlist_id", "last_at"}, "setting_rows": nil, "sftp_users": {"password_hash"}, "shifts": nil,
	"shop_places": {"key", "hash", "seen_at", "played_at", "told_at"}, "shop_says": nil, "status_works": nil,
	"shows": {"announced_for", "alerted_at", "returned_for"}, "smart_homes": nil, "stations": {"local_ads", "year_shown"}, "storage_locations": {"used_bytes", "mirror_at", "mirror_error", "doubles", "xray", "details", "acoust_id", "singing"},
	"streamers": {"password_hash", "blocked_until", "reminded_at", "ends_told"}, "support_plans": nil, "taken_shows": {"listeners", "checked_at", "aired_at", "error"}, "track_lyrics": nil, "user_roles": nil,
	"users": {"password_hash", "totp_secret", "recovery_codes", "theme", "panel", "access_told", "set_by", "set_at"}, "webhooks": {"last_error", "last_sent"},
	"seasons":     {"told"},
	"tapes":       {"clean_path", "clean_size", "clean_long", "found", "parts", "days", "state", "error", "sound_took", "words_took", "words_long", "done_at"},
	"shift_logs":  {"sessions", "ended_at", "tracks", "played", "messages", "voices", "calls", "guests", "troubles", "peak", "peak_at"},
	"templates":   nil,
	"year_pages":  nil,
	"submissions": {"mailed_at", "size", "problem", "kind", "kbps", "rate", "bits", "length", "sum"},
}

// linked are the tables that only say what goes with what: when one of the two is not there any more, the rest is put back.
var linked = map[string][2]string{"playlist_media": {"playlist_id:playlists", "media_id:media"}, "rotation_dates": {"media_id:media", ""}, "passages": {"from_id:media", "to_id:media"}, "playlist_folders": {"playlist_id:playlists", ""}, "user_roles": {"user_id:users", "role_id:roles"}, "role_permissions": {"role_id:roles", ""}}

const undoSQL = `
CREATE TABLE IF NOT EXISTS openregia_undo (id bigserial PRIMARY KEY, change bigint NOT NULL, tbl text NOT NULL, old jsonb, new jsonb);
CREATE INDEX IF NOT EXISTS openregia_undo_change ON openregia_undo (change);
CREATE OR REPLACE FUNCTION openregia_remember() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE was jsonb; now jsonb;
BEGIN
	IF TG_OP <> 'INSERT' THEN was := to_jsonb(OLD); END IF;
	IF TG_OP <> 'DELETE' THEN now := to_jsonb(NEW); END IF;
	IF TG_OP <> 'UPDATE' OR was - TG_ARGV IS DISTINCT FROM now - TG_ARGV THEN -- the arguments are the columns that do not count
		INSERT INTO openregia_undo (change, tbl, old, new) VALUES (current_setting('openregia.change')::bigint, TG_TABLE_NAME, was, now);
	END IF;
	RETURN NULL;
END $f$`

// Bare is a program without a database: for the tests.
func Bare(cfg Config) *App { return &App{appState: &appState{Cfg: cfg}} }

// keepChanges prepares the database.
func keepChanges(db *gorm.DB) error {
	if err := db.Exec(undoSQL).Error; err != nil {
		return err
	}
	var have []string
	db.Raw(`SELECT c.relname || ':' || encode(t.tgargs, 'escape') FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid WHERE t.tgname = 'openregia_remember' AND c.relnamespace = 'public'::regnamespace`).Scan(&have)
	for _, t := range slices.Sorted(maps.Keys(undoTables)) {
		cols := append([]string{"updated_at"}, undoTables[t]...)
		if slices.Contains(have, t+":"+strings.Join(cols, `\000`)+`\000`) || !db.Migrator().HasTable(t) {
			continue
		}
		if err := db.Exec(`DROP TRIGGER IF EXISTS openregia_remember ON ` + quoteName(t)).Error; err != nil {
			return err
		}
		if err := db.Exec(`CREATE TRIGGER openregia_remember AFTER INSERT OR UPDATE OR DELETE ON ` + quoteName(t) + ` FOR EACH ROW WHEN (current_setting('openregia.change', true) <> '') EXECUTE FUNCTION openregia_remember('` + strings.Join(cols, "', '") + `')`).Error; err != nil {
			return err
		}
	}
	return nil
}

// Kept tells whether a change left something that can be put back.
func (a *App) Kept(c *Change) bool {
	if c == nil || !c.Wrote() {
		return false
	}
	var ok bool
	a.DB.Raw(`SELECT EXISTS (SELECT 1 FROM openregia_undo WHERE change = ?)`, c.ID).Scan(&ok)
	return ok
}

// Closed is called once the request is over: a change that is too big is forgotten, and one that nobody wrote down gets a line in
// the activity log.
func (a *App) Closed(c *Change, user *model.User, what string, station uint) {
	c.End()
	if !c.Wrote() {
		return
	}
	var n int64
	a.DB.Raw(`SELECT count(*) FROM (SELECT 1 FROM openregia_undo WHERE change = ? LIMIT ?) x`, c.ID, changeMost+1).Scan(&n)
	if n > changeMost && c.files.Load() == 0 {
		_ = forgetChanges(a.DB, `change = ?`, c.ID)
	}
	if n > 0 && !c.Said() {
		ctx := context.WithValue(context.Background(), changeKey{}, c)
		a.With(ctx).Audit(user, "action", "", "", what, station, nil)
	}
}

// Touched is what putting a change back would do to the things that are looked after more.
type Touched struct {
	Stations, Tracks int  // it deletes them, because the change added them
	Roles            bool // who may do what
	Doors            bool // that, or the settings of the server
}

func (a *App) Touched(change int64) (t Touched) {
	a.DB.Raw(`SELECT count(*) FILTER (WHERE tbl = 'stations' AND old IS NULL) AS stations, count(*) FILTER (WHERE tbl = 'media' AND old IS NULL) AS tracks,
		coalesce(bool_or(tbl IN ('users', 'user_roles', 'roles', 'role_permissions')), false) AS roles,
		coalesce(bool_or(tbl IN ('users', 'user_roles', 'roles', 'role_permissions', 'setting_rows')), false) AS doors FROM openregia_undo WHERE change = ?`, change).Scan(&t)
	return
}

// undoRow is a row before and after. A table that begins with @ is about files: see bin.go.
type undoRow struct {
	ID       int64
	Tbl      string
	Old, New []byte
}

// PutBack is how it went.
type PutBack struct {
	Changed []string `json:"changed"` // what was changed again afterwards: with force it is put back all the same
}

// Undo puts back a change, in the name of somebody. The writes are a change too, when the context says so: it can be put back in
// its turn.
func (a *App) Undo(change int64, force bool, by *model.User) (*PutBack, error) {
	return a.undo(change, force, by, false)
}

// MayUndo tells whether somebody may give, and take, what putting a change back would: it tries, and leaves everything as it was.
func (a *App) MayUndo(change int64, by *model.User) error {
	_, err := a.undo(change, true, by, true)
	return err
}

// BeyondSome is MayUndo for a list, without trying: it looks at what each change left, and at who can do what now. Roles are the
// changes about who may do what, beyond those that would give, or take, what this person cannot.
func (a *App) BeyondSome(changes []int64, by *model.User) (roles, beyond map[int64]bool, err error) {
	roles, beyond = map[int64]bool{}, map[int64]bool{}
	if len(changes) == 0 || IsSuper(by.Lasts(nil)) {
		return roles, beyond, nil
	}
	var l []struct {
		ID, Change int64
		Tbl        string
		Old, New   []byte
	}
	if err := a.DB.Raw(`SELECT change, id, tbl, old, new FROM openregia_undo WHERE change IN ? AND tbl IN ? ORDER BY id DESC`, changes,
		append(slices.Collect(maps.Keys(doorTables)), "users", "user_roles", "roles", "role_permissions", "stations")).Scan(&l).Error; err != nil || len(l) == 0 {
		return roles, beyond, err
	}
	now, err := crewNow(a.DB)
	if err != nil {
		return roles, beyond, err
	}
	was, err := now.standing()
	if err != nil {
		return roles, beyond, err
	}
	rows, keys := map[int64][]undoRow{}, map[string][]string{"user_roles": {"user_id", "role_id"}}
	for _, r := range l {
		rows[r.Change] = append(rows[r.Change], undoRow{r.ID, r.Tbl, r.Old, r.New})
		if keys[r.Tbl] == nil {
			keys[r.Tbl] = []string{"id"}
		}
	}
	for change, rs := range rows {
		gone, edited, added := (&undoing{keys: keys}).sort(rs)
		w, err := whose(gone, edited, added)
		if err != nil {
			return roles, beyond, err
		}
		then := crew{}
		for t, m := range now {
			then[t] = maps.Clone(m)
		}
		for _, r := range slices.Concat(gone, edited, added) {
			if then[r.Tbl] == nil { // not about people and roles
				continue
			}
			roles[change] = true
			if err := then.put(r.Tbl, r.New, r.Old); err != nil {
				return roles, beyond, err
			}
		}
		s, err := then.standing()
		if err != nil {
			return roles, beyond, err
		}
		beyond[change] = !w.within(a.DB, by, was, s)
	}
	return roles, beyond, nil
}

func (a *App) undo(change int64, force bool, by *model.User, try bool) (*PutBack, error) {
	var rows []undoRow
	if change <= 0 {
		return nil, i18n.Err("this_change_can_no_longer_be")
	}
	if err := a.DB.Raw(`SELECT id, tbl, old, new FROM openregia_undo WHERE change = ? ORDER BY id DESC`, change).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, i18n.Err("this_change_can_no_longer_be")
	}
	keys := map[string][]string{}
	l, err := keyedTables(a.DB)
	if err != nil {
		return nil, err
	}
	for _, t := range l {
		keys[t.Name] = t.Keys
	}
	u := &undoing{a: a, keys: keys, cols: map[string][]string{}, change: change, touched: map[string]bool{}, stations: map[uint]bool{}, storages: map[uint]bool{}}
	defer u.back() // the files, when something goes wrong
	if !try {
		if err := u.files(rows); err != nil {
			return nil, err
		}
	}
	put := func(tx *gorm.DB, early bool) error {
		u.tx, u.conflicts = tx, nil
		gone, edited, added := u.sort(rows)
		w, err := whose(gone, edited, added)
		if err != nil {
			return err
		}
		was, err := w.read(tx)
		if err != nil {
			return err
		}
		// What was edited may have pointed at something that is gone, and now points at something that was added: it moves in
		// between. Who only ties two things together goes away first and comes back last, because there is one place for each.
		if err := u.removeAll(added, func(tie bool) bool { return tie || early }); err != nil {
			return err
		}
		if err := u.insertAll(gone, false); err != nil {
			return err
		}
		for _, r := range edited {
			if err := u.update(r); err != nil {
				return err
			}
		}
		if err := u.removeAll(added, func(tie bool) bool { return !tie && !early }); err != nil {
			return err
		}
		if err := u.insertAll(gone, true); err != nil {
			return err
		}
		if now, err := w.read(tx); err != nil {
			return err
		} else if !w.within(tx, by, was, now) {
			return ErrBeyond
		}
		if try {
			return errTried
		}
		if len(u.conflicts) > 0 && !force {
			return errConflicts
		}
		return tx.Exec(`UPDATE audit_logs SET undone_at = now() WHERE change = ?`, change).Error
	}
	err = a.DB.Transaction(func(tx *gorm.DB) error { return put(tx, false) })
	if e := (*pgconn.PgError)(nil); errors.As(err, &e) && e.Code == "23505" { // what was added has the name of what is gone
		err = a.DB.Transaction(func(tx *gorm.DB) error { return put(tx, true) })
	}
	if errors.Is(err, errTried) {
		return nil, nil
	}
	if errors.Is(err, errConflicts) {
		return &PutBack{Changed: u.conflicts}, nil
	}
	if err != nil {
		return nil, err
	}
	u.done = true
	a.DB.Exec(`DELETE FROM openregia_undo WHERE change = ? AND tbl LIKE '@%'`, change)
	for _, f := range u.after {
		if err := f(); err != nil {
			slog.Warn("something that was added stays", "err", err)
		}
	}
	u.refresh()
	return &PutBack{}, nil
}

var (
	errConflicts = errors.New("changed again")
	errTried     = errors.New("only tried")
	ErrBeyond    = i18n.Err("you_dont_have_permission_to_do") // it would give what who does it does not have
)

// touching is who and what may do more, or less, once a change is put back.
type touching struct {
	people, roles map[uint]bool // true: their own row is in the change, not only what ties them together
	moving        map[uint]bool // the roles that come back or go away whole
	stations      map[uint]bool // those that come back, with everything that is theirs
	doors         []entrance
}

// entrance is what lets somebody in by itself, and would be open again.
type entrance struct {
	station uint
	action  string // what it takes to open one
	until   *time.Time
}

// doorTables are the things that let somebody in without an account.
var doorTables = map[string]string{"streamers": "streamers", "sftp_users": "media", "computers": "webhooks", "deck_keys": "webhooks"}

func whose(gone, edited, added []undoRow) (*touching, error) {
	w := &touching{people: map[uint]bool{}, roles: map[uint]bool{}, moving: map[uint]bool{}, stations: map[uint]bool{}}
	type about struct {
		ID        uint       `json:"id"`
		UserID    uint       `json:"user_id"`
		RoleID    uint       `json:"role_id"`
		StationID uint       `json:"station_id"`
		IsActive  bool       `json:"is_active"`
		EndsAt    *time.Time `json:"ends_at"`
	}
	for i, l := range [][]undoRow{gone, edited, added} {
		for _, r := range l {
			if doorTables[r.Tbl] == "" && !slices.Contains([]string{"users", "user_roles", "roles", "role_permissions", "stations"}, r.Tbl) {
				continue
			}
			var old, set about
			if err := errors.Join(readRow(r.Old, &old), readRow(r.New, &set)); err != nil {
				return nil, err
			}
			x := old
			if i == 2 {
				x = set
			}
			switch r.Tbl {
			case "users":
				w.people[x.ID] = true
			case "user_roles":
				w.people[x.UserID] = w.people[x.UserID]
			case "roles":
				w.roles[x.ID] = true
				w.moving[x.ID] = i != 1
			case "role_permissions":
				w.roles[x.RoleID] = w.roles[x.RoleID]
			case "stations":
				w.stations[x.ID] = i == 0
			default:
				if i == 0 || i == 1 && r.Tbl == "streamers" && (old.IsActive && !set.IsActive || !sameMoment(old.EndsAt, set.EndsAt)) {
					w.doors = append(w.doors, entrance{x.StationID, doorTables[r.Tbl], x.EndsAt})
				}
			}
		}
	}
	return w, nil
}

func readRow(b []byte, v any) error {
	if len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, v)
}

func sameMoment(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

type standing struct {
	people map[uint]model.User
	roles  map[uint]model.Role
}

func (w *touching) read(tx *gorm.DB) (*standing, error) {
	s := &standing{people: map[uint]model.User{}, roles: map[uint]model.Role{}}
	if len(w.people) > 0 {
		var us []model.User
		if err := tx.Omit("Panel").Preload("Roles.Permissions").Where("id IN ?", slices.Collect(maps.Keys(w.people))).Find(&us).Error; err != nil {
			return nil, err
		}
		for _, u := range us {
			s.people[u.ID] = u
		}
	}
	if len(w.roles) > 0 {
		var rs []model.Role
		if err := tx.Preload("Permissions").Where("id IN ?", slices.Collect(maps.Keys(w.roles))).Find(&rs).Error; err != nil {
			return nil, err
		}
		for _, r := range rs {
			s.roles[r.ID] = r
		}
	}
	return s, nil
}

// within tells whether somebody could do by hand what has just been put back: give those roles, for that time, and touch those
// people and those roles. It is the rule of who edits them, see Covers. What comes back together with a role or with a station that
// was deleted counts only for what it gives.
func (w *touching) within(tx *gorm.DB, by *model.User, was, now *standing) bool {
	if IsSuper(by.Lasts(nil)) {
		return true
	}
	for id, own := range w.people {
		x, y := was.people[id], now.people[id]
		has := func(u *model.User, r model.Role, s model.Stay) bool {
			return slices.ContainsFunc(u.Given, func(o model.Role) bool { return o.ID == r.ID }) && sameMoment(u.Access[r.ID].From, s.From) && sameMoment(u.Access[r.ID].Until, s.Until)
		}
		given := slices.DeleteFunc(slices.Clone(y.Given), func(r model.Role) bool { return has(&x, r, y.Access[r.ID]) })
		taken := slices.DeleteFunc(slices.Clone(x.Given), func(r model.Role) bool { return has(&y, r, x.Access[r.ID]) })
		if !CoversFor(by, given, y.Access) {
			return false
		}
		if id == by.ID && len(given)+len(taken) == 0 { // their own name, their own email
			continue
		}
		if (own || slices.ContainsFunc(append(given, taken...), func(r model.Role) bool { return !w.moving[r.ID] })) && !(CoversFor(by, x.Given, x.Access) && CoversFor(by, y.Given, y.Access)) {
			return false
		}
	}
	for id, own := range w.roles {
		x, y := was.roles[id], now.roles[id]
		giver := by
		if until, held := RoleEnd(tx, id); held {
			giver = by.Lasts(until)
		}
		in := func(l []model.RolePermission, p model.RolePermission) bool {
			return slices.ContainsFunc(l, func(o model.RolePermission) bool { return o.ID == p.ID })
		}
		back := slices.DeleteFunc(slices.Clone(y.Permissions), func(p model.RolePermission) bool { return in(x.Permissions, p) })
		if !own && !slices.ContainsFunc(back, func(p model.RolePermission) bool { return !w.stations[p.StationID] }) && !slices.ContainsFunc(x.Permissions, func(p model.RolePermission) bool { return !in(y.Permissions, p) }) {
			if !Covers(giver, []model.Role{{Permissions: back}}) {
				return false
			}
			continue
		}
		if !Covers(by, []model.Role{x}) || !Covers(giver, []model.Role{y}) {
			return false
		}
	}
	for _, d := range w.doors {
		if len(by.Access) > 0 && !w.stations[d.station] && !CanStation(by.Lasts(d.until), d.station, d.action) { // who comes in for a time leaves none behind
			return false
		}
	}
	return true
}

// belongs are the tables whose rows need another one to be there first.
var belongs = []string{"media_xrays", "media_details", "media_points", "playlist_media", "playlist_folders", "schedule_items", "user_roles", "role_permissions", "live_sessions", "pads", "beds", "jingles", "auditions", "given_shows", "episodes", "board_items"}

// sort looks at what a change did to each row in the end, whatever it went through: what it deleted, edited and added.
func (u *undoing) sort(rows []undoRow) (gone, edited, added []undoRow) {
	net := map[string]*undoRow{}
	var order []string
	for _, r := range slices.Backward(rows) { // from the first
		if r.Tbl[0] == '@' {
			continue
		}
		m := object(r.Old)
		if m == nil {
			m = object(r.New)
		}
		k := r.Tbl
		for _, c := range u.keys[r.Tbl] {
			k += "|" + string(m[c])
		}
		if x := net[k]; x != nil {
			x.New = r.New
			continue
		}
		net[k] = &r
		order = append(order, k)
	}
	for _, k := range order {
		switch r := net[k]; {
		case r.Old == nil && r.New == nil:
		case r.Old == nil:
			added = append(added, *r)
		case r.New == nil:
			gone = append(gone, *r)
		default:
			edited = append(edited, *r)
		}
	}
	rank := func(x undoRow) int { return slices.Index(belongs, x.Tbl) }
	slices.SortStableFunc(gone, func(x, y undoRow) int { return cmp.Or(cmp.Compare(rank(x), rank(y)), strings.Compare(x.Tbl, y.Tbl)) })
	slices.Reverse(added)
	return
}

type undoing struct {
	a         *App
	tx        *gorm.DB
	keys      map[string][]string
	cols      map[string][]string
	change    int64
	conflicts []string
	touched   map[string]bool
	stations  map[uint]bool
	storages  map[uint]bool
	retag     []uint // tracks whose details are in the file too
	moved     []func()
	after     []func() error // once the database is all right
	done      bool
}

func (u *undoing) back() {
	if !u.done {
		for _, f := range slices.Backward(u.moved) {
			f()
		}
	}
}

// columns are those of the table, as it is today.
func (u *undoing) columns(t string) []string {
	if c, ok := u.cols[t]; ok {
		return c
	}
	var c []string
	u.tx.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = ? AND is_generated = 'NEVER'`, t).Scan(&c)
	u.cols[t] = c
	return c
}

func (u *undoing) see(t string, row map[string]json.RawMessage) {
	u.touched[t] = true
	num := func(k string) uint { n, _ := strconv.ParseUint(string(row[k]), 10, 64); return uint(n) }
	if n := num("station_id"); n > 0 {
		u.stations[n] = true
	}
	switch t {
	case "stations":
		u.stations[num("id")] = true
	case "media":
		u.storages[num("storage_id")] = true
	}
}

// name is how people call a row.
func rowName(t string, row map[string]json.RawMessage) string {
	for _, k := range []string{"name", "title", "label", "display_name", "username", "email", "question", "comment", "path", "number"} {
		var s string
		if json.Unmarshal(row[k], &s) == nil && s != "" {
			return s
		}
	}
	return ""
}

func (u *undoing) conflict(t string, row map[string]json.RawMessage) {
	if _, ok := linked[t]; ok {
		return
	}
	if n := rowName(t, row); !slices.Contains(u.conflicts, n) {
		u.conflicts = append(u.conflicts, n)
	}
}

func quotedAll(l []string) string {
	q := make([]string, len(l))
	for i, c := range l {
		q[i] = quoteName(c)
	}
	return strings.Join(q, ", ")
}

// where finds a row by its key.
func (u *undoing) where(t string, row map[string]json.RawMessage) (string, error) {
	if len(u.keys[t]) == 0 {
		return "", fmt.Errorf("the table %s has no key", t)
	}
	l := make([]string, len(u.keys[t]))
	for i, k := range u.keys[t] {
		l[i] = "t." + quoteName(k) + " = r." + quoteName(k)
	}
	return strings.Join(l, " AND "), nil
}

func (u *undoing) insert(t string, rows []undoRow) error {
	var all []json.RawMessage
	have := map[string]bool{}
	for _, r := range rows {
		m := map[string]json.RawMessage{}
		if err := json.Unmarshal(r.Old, &m); err != nil {
			return err
		}
		u.see(t, m)
		for k := range m {
			have[k] = true
		}
		all = append(all, r.Old)
	}
	cols := slices.DeleteFunc(slices.Clone(u.columns(t)), func(c string) bool { return !have[c] })
	if len(cols) == 0 { // the table is not there any more
		return nil
	}
	b, _ := json.Marshal(all)
	q := "INSERT INTO " + quoteName(t) + " (" + quotedAll(cols) + ") SELECT " + quotedAll(cols) + " FROM jsonb_populate_recordset(NULL::" + quoteName(t) + ", ?::jsonb) r"
	l, soft := linked[t]
	var both []string
	for _, x := range l {
		if col, other, ok := strings.Cut(x, ":"); ok {
			both = append(both, "EXISTS (SELECT 1 FROM "+quoteName(other)+" o WHERE o.id = r."+quoteName(col)+")")
		}
	}
	if len(both) > 0 {
		q += " WHERE " + strings.Join(both, " AND ")
	}
	r := u.tx.Exec(q+" ON CONFLICT DO NOTHING", string(b))
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected < int64(len(rows)) && !soft {
		for _, x := range rows {
			m := map[string]json.RawMessage{}
			_ = json.Unmarshal(x.Old, &m)
			w, err := u.where(t, m)
			if err != nil {
				return err
			}
			var here bool
			u.tx.Raw("SELECT EXISTS (SELECT 1 FROM "+quoteName(t)+" t, jsonb_populate_record(NULL::"+quoteName(t)+", ?::jsonb) r WHERE "+w+")", string(x.Old)).Scan(&here)
			if !here { // another one has its name, or its place
				return i18n.Err("name_has_taken_its_place", "name", rowName(t, m))
			}
		}
	}
	return nil
}

func (u *undoing) remove(r undoRow) error {
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(r.New, &m); err != nil {
		return err
	}
	u.see(r.Tbl, m)
	w, err := u.where(r.Tbl, m)
	if err != nil {
		return err
	}
	var later bool
	u.tx.Raw(`SELECT EXISTS (SELECT 1 FROM openregia_undo t, jsonb_populate_record(NULL::`+quoteName(r.Tbl)+`, ?::jsonb) r WHERE t.tbl = ? AND t.change > ? AND `+u.jsonWhere(r.Tbl)+
		` AND NOT EXISTS (SELECT 1 FROM audit_logs a WHERE a.change = t.change AND a.undone_at IS NOT NULL))`, string(r.New), r.Tbl, u.change).Scan(&later)
	if later {
		u.conflict(r.Tbl, m)
	}
	// What was added may have brought a file with it, or a whole station.
	str := func(k string) (s string) { _ = json.Unmarshal(m[k], &s); return }
	num := func(k string) uint { n, _ := strconv.ParseUint(string(m[k]), 10, 64); return uint(n) }
	switch r.Tbl {
	case "stations":
		u.after = append(u.after, func() error { return u.a.DeleteStation(num("id"), false) })
		delete(u.stations, num("id"))
		return nil
	case "media":
		u.after = append(u.after, func() error { return u.a.dropFile(num("storage_id"), str("path")) })
	case "episodes":
		var p model.Podcast
		if str("media_path") != "" && u.tx.First(&p, num("podcast_id")).Error == nil {
			u.after = append(u.after, func() error { return u.a.dropFile(p.StorageID, str("media_path")) })
		}
	}
	return u.tx.Exec("DELETE FROM "+quoteName(r.Tbl)+" t USING jsonb_populate_record(NULL::"+quoteName(r.Tbl)+", ?::jsonb) r WHERE "+w, string(r.New)).Error
}

// jsonWhere finds the rows of the notes that are about the same thing.
func (u *undoing) jsonWhere(t string) string {
	l := make([]string, len(u.keys[t]))
	for i, k := range u.keys[t] {
		name := "'" + strings.ReplaceAll(k, "'", "''") + "'"
		l[i] = "coalesce(t.new, t.old) -> " + name + " = to_jsonb(r) -> " + name
	}
	return strings.Join(l, " AND ")
}

// same tells whether two values are. A secret is sealed again every time it is saved: what counts is what is inside.
func (u *undoing) same(place string, x, y json.RawMessage) bool {
	if string(x) == string(y) {
		return true
	}
	var a, b string
	if json.Unmarshal(x, &a) != nil || json.Unmarshal(y, &b) != nil || !vault.Locked(a) || !vault.Locked(b) {
		return false
	}
	a, e1 := u.a.Keys.Open(place, a)
	b, e2 := u.a.Keys.Open(place, b)
	return e1 == nil && e2 == nil && a == b
}

func object(b json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if len(b) == 0 || b[0] != '{' || json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// goBack gives a value as it was before the change, when it is still what the change made of it. Of a group of settings only
// those that changed go back: the others may have been touched afterwards, and have nothing to do with it.
func (u *undoing) goBack(place string, was, set, now json.RawMessage) (out json.RawMessage, clash bool) {
	a, b, c := object(was), object(set), object(now)
	if a == nil || b == nil || c == nil {
		return was, !u.same(place, set, now)
	}
	for k := range maps.Keys(merge(a, b)) {
		inside := place
		if place == "setting_rows.value" {
			inside = "settings." + k
		}
		if (a[k] == nil) == (b[k] == nil) && u.same(inside, a[k], b[k]) {
			continue
		}
		clash = clash || !u.same(inside, b[k], c[k])
		if a[k] == nil {
			delete(c, k)
		} else {
			c[k] = a[k]
		}
	}
	out, _ = json.Marshal(c)
	return out, clash
}

func merge(a, b map[string]json.RawMessage) map[string]json.RawMessage {
	m := maps.Clone(a)
	maps.Copy(m, b)
	return m
}

func (u *undoing) update(r undoRow) error {
	was, set := object(r.Old), object(r.New)
	u.see(r.Tbl, set)
	w, err := u.where(r.Tbl, set)
	if err != nil {
		return err
	}
	var cols []string
	for _, c := range u.columns(r.Tbl) {
		if old, ok := was[c]; ok && c != "updated_at" && !slices.Contains(undoTables[r.Tbl], c) && !u.same(r.Tbl+"."+c, old, set[c]) {
			cols = append(cols, c)
		}
	}
	if len(cols) == 0 {
		return nil
	}
	from := "jsonb_populate_record(NULL::" + quoteName(r.Tbl) + ", ?::jsonb) r WHERE " + w
	var b []byte
	if err := u.tx.Raw("SELECT to_jsonb(t) FROM "+quoteName(r.Tbl)+" t, "+from+" FOR UPDATE OF t", string(r.New)).Row().Scan(&b); errors.Is(err, sql.ErrNoRows) { // it was deleted afterwards
		u.conflict(r.Tbl, set)
		return nil
	} else if err != nil {
		return err
	}
	now := object(b)
	sets := make([]string, len(cols))
	for i, c := range cols {
		v, clash := u.goBack(r.Tbl+"."+c, was[c], set[c], now[c])
		if clash {
			u.conflict(r.Tbl, object(b))
		}
		now[c], sets[i] = v, quoteName(c)+" = r."+quoteName(c)
	}
	if r.Tbl == "media" && slices.ContainsFunc(cols, func(c string) bool {
		return slices.Contains([]string{"title", "artist", "artists", "album", "genre", "lyrics", "isrc", "year", "label", "composer", "art_at"}, c)
	}) {
		id, _ := strconv.ParseUint(string(set["id"]), 10, 64)
		u.retag = append(u.retag, uint(id))
	}
	b, _ = json.Marshal(now)
	return u.tx.Exec("UPDATE "+quoteName(r.Tbl)+" t SET "+strings.Join(sets, ", ")+" FROM "+from, string(b)).Error
}

func (u *undoing) removeAll(added []undoRow, which func(tie bool) bool) error {
	for _, r := range added {
		if _, tie := linked[r.Tbl]; which(tie) {
			if err := u.remove(r); err != nil {
				return err
			}
		}
	}
	return nil
}

// insertAll puts back the rows that are gone: either those that tie two others together, or all the rest.
func (u *undoing) insertAll(gone []undoRow, ties bool) error {
	for len(gone) > 0 { // those of the same table, all together
		n := 1
		for n < len(gone) && gone[n].Tbl == gone[0].Tbl && n < 1000 {
			n++
		}
		if _, tie := linked[gone[0].Tbl]; tie == ties {
			if err := u.insert(gone[0].Tbl, gone[:n]); err != nil {
				return err
			}
		}
		gone = gone[n:]
	}
	return nil
}

// refresh tells who keeps something by heart.
func (u *undoing) refresh() {
	a := u.a
	if u.touched["setting_rows"] {
		if err := a.loadSettings(); err != nil {
			slog.Error("the settings that were put back cannot be read", "err", err)
		}
	}
	for id := range u.storages {
		a.storageChanged(id)
	}
	for _, id := range u.retag {
		var m model.Media
		if a.DB.First(&m, id).Error == nil {
			_ = a.SaveTags(&m, true)
		}
	}
	all := len(u.stations) == 0
	var ids []uint
	a.DB.Model(&model.Station{}).Pluck("id", &ids)
	for _, id := range ids {
		if all || u.stations[id] {
			a.stationPutBack(id, u.touched)
		}
	}
	if u.touched["bulletin_plans"] {
		a.letters.forget()
	}
	if u.touched["month_posts"] {
		a.monthly.forget()
	}
	if u.touched["events"] {
		a.EventsChanged()
	}
	if u.touched["phone_lines"] {
		a.TendPhones()
	}
	if u.touched["smart_homes"] {
		a.TendHomes()
	}
	if u.touched["music_sources"] {
		a.SourcesChanged()
	}
	if u.touched["eyes"] {
		a.EyesChanged()
	}
	if u.touched["archive_items"] {
		go a.archivePutBack()
	}
	if u.touched["status_works"] {
		a.WorksChanged()
	}
}

// stationPutBack makes a station look again at what it knows by heart.
func (a *App) stationPutBack(id uint, touched map[string]bool) {
	e := a.Engine(id)
	if touched["campaigns"] || touched["support_plans"] {
		a.SyncLocal(id)
	}
	e.Reload()
	e.MarkDirty()
	e.ForgetTaken()
	e.SongsChanged()
	e.SyncVideo()
	e.GoalChanged()
	e.numbers.forget()
	e.SupportChanged()
	e.MatchChanged()
	if touched["stations"] && e.Station().IsEnabled && !e.Running() {
		if err := e.Start(); err != nil {
			slog.Warn("a station that was put back does not start", "station", id, "err", err)
		}
	}
	if touched["year_pages"] {
		e.markYear()
	}
	if touched["seasons"] || touched["shows"] {
		e.tendSeasons(time.Now())
		a.Bus.Publish(id, "seasons", nil, false)
	}
	a.Bus.Publish(id, "media", nil, false)
}

// forgetChanges takes away what some changes left: they cannot be put back any more. Who could do what in the last days stays all the
// same, because the second yes asks for it (see MadeAlone): without names and without secrets, and under the number of its change with
// a minus, where nothing finds it to put it back.
func forgetChanges(db *gorm.DB, where string, args ...any) error {
	bare := func(c string) string {
		return c + ` = CASE WHEN tbl = 'users' AND ` + c + ` IS NOT NULL THEN jsonb_build_object('id', ` + c + `->'id', 'access', ` + c + `->'access', 'set_by', ` + c + `->'set_by', 'set_at', ` + c + `->'set_at') ELSE ` + c + ` END`
	}
	if err := db.Exec(`UPDATE openregia_undo SET change = -change, `+bare("old")+`, `+bare("new")+` WHERE change > ? AND tbl IN ('users', 'user_roles', 'roles', 'role_permissions') AND (`+where+`)`, append([]any{time.Now().Add(-twoFresh).UnixMicro()}, args...)...).Error; err != nil {
		return err
	}
	return db.Exec(`DELETE FROM openregia_undo WHERE change > 0 AND (`+where+`)`, args...).Error
}

// tendChanges forgets the old ones.
func (a *App) tendChanges() {
	a.DB.Exec(`DELETE FROM openregia_undo WHERE change < 0 AND change > ?`, -time.Now().Add(-twoFresh).UnixMicro()) // see forgetChanges
	a.DB.Exec(`DELETE FROM openregia_undo WHERE change BETWEEN 0 AND ? AND tbl NOT LIKE '@%' AND change NOT IN (SELECT change FROM openregia_undo WHERE tbl LIKE '@%')`, time.Now().AddDate(0, 0, -changesDays).UnixMicro())
	_ = forgetChanges(a.DB, `tbl NOT LIKE '@%' AND id <= (SELECT id FROM openregia_undo ORDER BY id DESC OFFSET ? LIMIT 1)`, changesMost)
}
