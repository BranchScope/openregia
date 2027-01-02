package core

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The database that looks after itself. PostgreSQL begins with settings good for a computer of twenty years ago, and nobody who runs a
// radio wants to read its manual: here it gets its share of the memory, and once a night, in the hour with the fewest listeners, its
// tables are cleaned and the indexes that grew too much are made again, without stopping anybody. What a person has set is never touched.

const (
	careRow      = "database"
	careLongest  = time.Hour
	careEvery    = 20 * time.Hour
	indexSmall   = 50 << 20 // bytes: a smaller index is not worth the work
	indexGrown   = 2.0      // times what it should weigh
	careTolerate = 0.05     // dead rows, out of those alive
)

// careNotes is what is remembered of the database, in a row of the settings.
type careNotes struct {
	Ours    map[string]string  `json:"ours"`    // the settings written by OpenRegia: if one is different now, somebody has changed it
	PerRow  map[string]float64 `json:"per_row"` // bytes for each row of an index that was just made again
	Last    *CareRun           `json:"last"`
	Cleaned map[string]int64   `json:"cleaned"` // when each table had its deeper cleaning
}

// The notes are about the database they are in, and not about the one a backup was made from: a restore leaves them as they were.
// The triggers of the continuous backup go first: they came back with the tables, and the list they write in did not.
const (
	keepCare = `CREATE TEMP TABLE care_kept (value text);
		DO $$ BEGIN IF to_regclass('public.setting_rows') IS NOT NULL THEN INSERT INTO care_kept SELECT value::text FROM public.setting_rows WHERE key = '` + careRow + `'; END IF; END $$`
	putCare = forgetMoments + `DO $$ BEGIN IF to_regclass('public.setting_rows') IS NOT NULL THEN DELETE FROM public.setting_rows WHERE key = '` + careRow + `';
		INSERT INTO public.setting_rows (key, value) SELECT '` + careRow + `', value::jsonb FROM pg_temp.care_kept; END IF; END $$`
)

// CareRun is what was done in a night.
type CareRun struct {
	At      time.Time      `json:"at"`
	Seconds int            `json:"seconds"`
	Tables  int            `json:"tables"` // cleaned
	Indexes []RebuiltIndex `json:"indexes"`
	Error   string         `json:"error"`
}

// RebuiltIndex is an index that was made again, and how much it weighed.
type RebuiltIndex struct {
	Name   string `json:"name"`
	Before int64  `json:"before"`
	After  int64  `json:"after"`
}

// dbCare is the care of the database of this server.
type dbCare struct {
	mu   sync.Mutex // one at a time
	busy bool
	at   sync.Mutex // for busy
}

// DatabaseView is what the page shows.
type DatabaseView struct {
	On       bool        `json:"on"`
	Version  string      `json:"version"`
	Size     int64       `json:"size"`
	Memory   int         `json:"memory"` // MB of its computer
	Settings []DBSetting `json:"settings"`
	Own      bool        `json:"own"` // OpenRegia may change its settings
	Busy     bool        `json:"busy"`
	Last     *CareRun    `json:"last"`
}

// DBSetting is a setting of the database that OpenRegia looks after.
type DBSetting struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Wanted  string `json:"wanted"`
	Theirs  bool   `json:"theirs"`  // a person has chosen it
	Waiting bool   `json:"waiting"` // for the database to start again
}

// wishes are the settings for a computer with so many MB of memory, which the database shares with OpenRegia and with the sound.
// size: how big the database is, in MB. To keep in memory more than there is to read would only cost memory.
func wishes(memory, size int, small bool) map[string]string {
	mb := func(n, low, high int) string { return strconv.Itoa(min(max(n, low), high)) + "MB" }
	useful := 128 // in steps, so that it does not change at every start
	for useful < size*3/2 {
		useful *= 2
	}
	w := map[string]string{
		"shared_buffers":                        mb(min(memory/8, useful), 32, 2048),
		"effective_cache_size":                  mb(memory/2, 128, 1<<20),
		"work_mem":                              mb(memory/256, 4, 32),
		"maintenance_work_mem":                  mb(memory/16, 32, 512),
		"autovacuum_vacuum_scale_factor":        "0.05", // a fifth of a table with ten million rows is a lot of dead ones
		"autovacuum_vacuum_insert_scale_factor": "0.05",
		"autovacuum_analyze_scale_factor":       "0.03",
		"enable_parallel_hash":                  "off", // it wants the memory that Docker limits to 64 MB, and the question fails
	}
	if small {
		w["shared_buffers"], w["work_mem"], w["maintenance_work_mem"] = "32MB", "4MB", "32MB"
		w["autovacuum_max_workers"] = "1"
		w["max_parallel_workers_per_gather"] = "0" // each one is a process with memory of its own
		w["max_parallel_maintenance_workers"] = "0"
	}
	return w
}

// written is a line of the files of the database. The last one with a name wins.
type written struct{ Name, Setting, File string }

// theirs are the settings that a person has chosen: on the command line, in the file, or with ALTER SYSTEM after us.
func theirs(lines []written, command string, own map[string]string, names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		last := written{}
		for _, l := range lines {
			if strings.EqualFold(l.Name, n) {
				last = l
			}
		}
		switch {
		case regexp.MustCompile(`(?i)\b` + strings.ReplaceAll(n, "_", "[_-]") + `\b`).MatchString(command):
			out[n] = true
		case strings.HasSuffix(last.File, "postgresql.auto.conf"):
			out[n] = own[n] != last.Setting
		case last.Name != "":
			out[n] = n != "shared_buffers" || last.Setting != "128MB" // initdb writes this one by itself
		}
	}
	return out
}

// dbFiles reads how the database is set. An error: it is not ours to change.
func (a *App) dbFiles() (lines []written, command string, memory, size int, err error) {
	var super bool
	if err = a.DB.Raw(`SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Row().Scan(&super); err != nil {
		return
	}
	if !super {
		return nil, "", 0, 0, errNotOurs
	}
	if err = a.DB.Raw(`SELECT name, coalesce(setting, '') AS setting, sourcefile AS file FROM pg_file_settings WHERE name IS NOT NULL ORDER BY seqno`).Scan(&lines).Error; err != nil {
		return
	}
	var set []written // for the database or for the user: these win over the files
	if err = a.DB.Raw(`SELECT split_part(c, '=', 1) AS name, '' AS setting, 'role' AS file FROM pg_db_role_setting, unnest(setconfig) c`).Scan(&set).Error; err != nil {
		return
	}
	lines = append(lines, set...)
	var info, group string
	if err = a.DB.Raw(`SELECT coalesce(pg_read_file('postmaster.opts', 0, 20000, true), ''), coalesce(pg_read_file('/proc/meminfo', 0, 4000, true), ''), coalesce(pg_read_file('/sys/fs/cgroup/memory.max', 0, 100, true), ''), pg_database_size(current_database()) / 1048576`).Row().Scan(&command, &info, &group, &size); err != nil {
		return
	}
	return lines, command, dbMemory(info, group), size, nil
}

var errNotOurs = fmt.Errorf("the user of the database may not change its settings")

var memTotal = regexp.MustCompile(`MemTotal:\s*(\d+) kB`)

// dbMemory is the memory of the computer of the database, in MB, or what its container is allowed.
func dbMemory(info, group string) int {
	n := 0
	if m := memTotal.FindStringSubmatch(info); m != nil {
		n, _ = strconv.Atoi(m[1])
		n /= 1024
	}
	if most, err := strconv.ParseInt(strings.TrimSpace(group), 10, 64); err == nil && most > 0 && (n == 0 || int(most>>20) < n) {
		n = int(most >> 20)
	}
	return n
}

func (a *App) careNotes() (n careNotes) {
	var row model.SettingRow
	if a.DB.Limit(1).Find(&row, "key = ?", careRow).RowsAffected > 0 {
		_ = json.Unmarshal(row.Value, &n)
	}
	if n.Ours == nil {
		n.Ours = map[string]string{}
	}
	if n.PerRow == nil {
		n.PerRow = map[string]float64{}
	}
	if n.Cleaned == nil {
		n.Cleaned = map[string]int64{}
	}
	return
}

// SetDatabase gives the database its settings, or takes back those it was given. It runs when OpenRegia starts: the memory may be another one.
func (a *App) SetDatabase(on bool) error {
	a.care.mu.Lock()
	defer a.care.mu.Unlock()
	n := a.careNotes()
	if !on && len(n.Ours) == 0 {
		return nil
	}
	lines, command, memory, size, err := a.dbFiles()
	if err != nil {
		if err == errNotOurs {
			return nil
		}
		return err
	}
	for k := range n.Ours { // somebody took it away: it is not written any more
		if !slices.ContainsFunc(lines, func(l written) bool { return l.Name == k && strings.HasSuffix(l.File, "postgresql.auto.conf") }) {
			delete(n.Ours, k)
		}
	}
	want := map[string]string{}
	if on && memory > 0 {
		want = wishes(memory, size, a.Cfg.Small)
	}
	names := slices.Sorted(maps.Keys(maps.Collect(func(yield func(string, bool) bool) {
		for _, m := range []map[string]string{want, n.Ours} {
			for k := range m {
				if !yield(k, true) {
					return
				}
			}
		}
	})))
	not := theirs(lines, command, n.Ours, names)
	changed := false
	err = a.DB.Connection(func(db *gorm.DB) error { // the names and the values are the ones above, and nothing from outside
		for _, k := range names {
			v, was := want[k], n.Ours[k]
			if not[k] {
				delete(n.Ours, k)
				continue
			}
			if v == was {
				continue
			}
			q := "ALTER SYSTEM RESET " + k
			if v != "" {
				q = "ALTER SYSTEM SET " + k + " = '" + v + "'"
			}
			if err := db.Exec(q).Error; err != nil {
				return err
			}
			if changed = true; v == "" {
				delete(n.Ours, k)
			} else {
				n.Ours[k] = v
			}
		}
		return db.Exec("SELECT pg_reload_conf()").Error
	})
	if e := putRow(a.DB, careRow, n); err == nil {
		err = e
	}
	if changed {
		slog.Info("the settings of the database have changed", "memory", memory, "settings", len(n.Ours))
	}
	return err
}

// Database is how the database is doing.
func (a *App) Database() *DatabaseView {
	v := &DatabaseView{On: a.Settings().DatabaseCare, Settings: []DBSetting{}}
	_ = a.DB.Raw(`SELECT current_setting('server_version'), pg_database_size(current_database())`).Row().Scan(&v.Version, &v.Size)
	v.Version = strings.Fields(v.Version + " ")[0]
	n := a.careNotes()
	v.Last = n.Last
	a.care.at.Lock()
	v.Busy = a.care.busy
	a.care.at.Unlock()
	lines, command, memory, size, err := a.dbFiles()
	if err != nil {
		return v
	}
	v.Own, v.Memory = true, memory
	want := wishes(memory, size, a.Cfg.Small)
	names := slices.Sorted(maps.Keys(want))
	not := theirs(lines, command, n.Ours, names)
	var now []struct {
		Name, Value string
		Waiting     bool
	}
	// reset_val and not setting: the connections of OpenRegia change some for themselves.
	a.DB.Raw(`SELECT name, CASE WHEN unit IN ('kB', '8kB', 'MB') THEN (reset_val::bigint * pg_size_bytes(CASE unit WHEN '8kB' THEN '8 kB' ELSE '1 ' || unit END) / 1048576) || 'MB' ELSE reset_val END AS value, pending_restart AS waiting FROM pg_settings WHERE name IN ? ORDER BY name`, names).Scan(&now)
	for _, s := range now {
		v.Settings = append(v.Settings, DBSetting{Name: s.Name, Value: s.Value, Wanted: want[s.Name], Theirs: not[s.Name], Waiting: s.Waiting && !not[s.Name]})
	}
	return v
}

// tendDatabase runs every minute, and looks after the database once a night.
func (a *App) tendDatabase() {
	if !a.Settings().DatabaseCare {
		return
	}
	now := time.Now()
	if now.Minute() < 10 || now.Minute() > 30 { // after the backup of the same hour, and with time left before the next
		return
	}
	if n := a.careNotes(); n.Last != nil && now.Sub(n.Last.At) < careEvery {
		return
	}
	if quietHour(now.Truncate(time.Hour), 0, 7, a.peopleByHour()).Hour() != now.Hour() || a.badMoment(now) != "" {
		return
	}
	_ = a.CareForDatabase()
}

// CareForDatabase cleans the tables and makes again the indexes that grew too much. Nobody has to wait for it: both things go on while the
// tables are in use.
func (a *App) CareForDatabase() error {
	a.care.at.Lock()
	if a.care.busy {
		a.care.at.Unlock()
		return i18n.Err("the_database_is_already_being_looked_after")
	}
	a.care.busy = true
	a.care.at.Unlock()
	defer func() { a.care.at.Lock(); a.care.busy = false; a.care.at.Unlock() }()
	a.care.mu.Lock()
	defer a.care.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, careLongest)
	defer cancel()
	n := a.careNotes()
	run := &CareRun{At: time.Now(), Indexes: []RebuiltIndex{}}
	err := a.DB.WithContext(ctx).Connection(func(db *gorm.DB) error {
		defer db.WithContext(context.WithoutCancel(ctx)).Exec("RESET vacuum_cost_delay") // the connection is used again for something else
		if err := db.Exec("SET vacuum_cost_delay = '2ms'").Error; err != nil {           // a little at a time: the disk is for who listens, too
			return err
		}
		if err := a.cleanTables(ctx, db, &n, run); err != nil {
			return err
		}
		return a.rebuildIndexes(ctx, db, &n, run)
	})
	run.Seconds = int(time.Since(run.At).Seconds())
	if err != nil {
		run.Error = err.Error()
		slog.Warn("the database was not looked after to the end", "err", err)
	}
	n.Last = run
	slog.Info("the database was looked after", "tables", run.Tables, "indexes", len(run.Indexes), "seconds", run.Seconds)
	return cmp.Or(putRow(a.DB, careRow, n), err)
}

func (a *App) cleanTables(ctx context.Context, db *gorm.DB, n *careNotes, run *CareRun) error {
	var l []struct {
		Name                string
		Live, Dead, Changed float64
		Age                 int64
	}
	if err := db.Raw(`SELECT s.relname AS name, s.n_live_tup AS live, s.n_dead_tup AS dead, s.n_mod_since_analyze + s.n_ins_since_vacuum AS changed, age(c.relfrozenxid) AS age
		FROM pg_stat_user_tables s JOIN pg_class c ON c.oid = s.relid WHERE s.schemaname = 'public' AND c.relkind = 'r' ORDER BY s.n_dead_tup DESC`).Scan(&l).Error; err != nil {
		return err
	}
	for _, t := range l {
		deep := t.Age > 100_000_000 && time.Since(time.Unix(n.Cleaned[t.Name], 0)) > 30*24*time.Hour
		if !deep && t.Dead < max(1000, t.Live*careTolerate) && t.Changed < max(1000, t.Live*careTolerate) {
			continue
		}
		how := "ANALYZE, PARALLEL 0"
		if deep {
			how += ", FREEZE"
		}
		if err := db.Exec("VACUUM (" + how + ") public." + quoteName(t.Name)).Error; err != nil {
			return err
		}
		if run.Tables++; deep {
			n.Cleaned[t.Name] = time.Now().Unix()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

// bigIndex is an index with what is needed to tell how much it should weigh.
type bigIndex struct {
	Name, Kind string
	Size       int64
	Rows       float64
	Width      float64 // of what it holds, on average
}

// grown tells whether an index weighs much more than it should.
func (x *bigIndex) grown(perRow map[string]float64) bool {
	if x.Size < indexSmall || x.Rows < 0 {
		return false
	}
	each := perRow[x.Name] // measured, the last time it was made again
	if each == 0 {
		if x.Kind != "btree" {
			each = 2 * (x.Width + 16) // these leave more room, and nobody knows how much
		} else {
			each = (x.Width + 16) * 1.25
		}
	}
	return float64(x.Size) > indexGrown*(each*x.Rows+float64(indexSmall)/10)
}

func (a *App) rebuildIndexes(ctx context.Context, db *gorm.DB, n *careNotes, run *CareRun) error {
	// What is left of a try that was interrupted: it takes up room and nobody reads it.
	var left []string
	if err := db.Raw(`SELECT c.relname FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE NOT i.indisvalid AND c.relnamespace = 'public'::regnamespace AND c.relname ~ '_cc(new|old)[0-9]*$'`).Scan(&left).Error; err != nil {
		return err
	}
	for _, x := range left {
		if err := db.Exec("DROP INDEX CONCURRENTLY IF EXISTS public." + quoteName(x)).Error; err != nil {
			return err
		}
	}
	const look = `SELECT c.relname AS name, m.amname AS kind, pg_relation_size(c.oid) AS size, CASE WHEN i.indpred IS NULL THEN t.reltuples ELSE c.reltuples END AS rows,
			coalesce((SELECT sum(s.avg_width) FROM pg_stats s JOIN pg_attribute f ON f.attrelid = t.oid AND f.attname = s.attname WHERE s.schemaname = 'public' AND s.tablename = t.relname AND f.attnum = ANY (i.indkey)), 0)
			+ coalesce((SELECT sum(s.avg_width) FROM pg_stats s WHERE s.schemaname = 'public' AND s.tablename = c.relname), 0) AS width
		FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_class t ON t.oid = i.indrelid JOIN pg_am m ON m.oid = c.relam
		WHERE c.relnamespace = 'public'::regnamespace AND i.indisvalid AND c.relkind = 'i'`
	var l []bigIndex
	if err := db.Raw(look + ` ORDER BY pg_relation_size(c.oid) DESC`).Scan(&l).Error; err != nil {
		return err
	}
	for i := range l {
		x := &l[i]
		if !x.grown(n.PerRow) {
			continue
		}
		if !a.HasRoom(2 * x.Size) { // the new one is made next to the old one
			continue
		}
		if err := db.Exec("REINDEX INDEX CONCURRENTLY public." + quoteName(x.Name)).Error; err != nil {
			return err
		}
		var now bigIndex
		if err := db.Raw(look+` AND c.relname = ?`, x.Name).Scan(&now).Error; err != nil {
			return err
		}
		if now.Rows > 0 {
			n.PerRow[x.Name] = float64(now.Size) / now.Rows
		}
		run.Indexes = append(run.Indexes, RebuiltIndex{Name: x.Name, Before: x.Size, After: now.Size})
	}
	return ctx.Err()
}

// pgTool is the program that goes with the version of the database: pg_dump refuses one newer than itself.
func (a *App) pgTool(name string) string {
	var v int
	if a.DB != nil && a.DB.Raw("SELECT current_setting('server_version_num')::int").Row().Scan(&v) == nil {
		if p := fmt.Sprintf("/usr/lib/postgresql/%d/bin/%s", v/10000, name); isFile(p) {
			return p
		}
	}
	return name
}

func isFile(p string) bool {
	s, err := os.Stat(p)
	return err == nil && s.Mode().IsRegular()
}
