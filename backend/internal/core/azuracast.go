package core

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// Moving from AzuraCast. Its backup is an archive with a dump of the database and, unless one leaves it out, the music.
// Stations, playlists, schedule, DJs and qualities come over; what was here stays as it is.

// Move is a move under way, or the last one.
type Move struct {
	Running  bool           `json:"running"`
	Step     string         `json:"step"`  // files, music, stations
	Files    int            `json:"files"` // taken out of the backup so far
	Bytes    int64          `json:"bytes"`
	Error    string         `json:"error"`
	Stations []MovedStation `json:"stations"`
}

type MovedStation struct {
	ID        uint     `json:"id"`
	Name      string   `json:"name"`
	Tracks    int      `json:"tracks"`
	Missing   int      `json:"missing"` // known to AzuraCast, but not in the backup
	Playlists int      `json:"playlists"`
	Slots     int      `json:"slots"`
	DJs       int      `json:"djs"`
	Mounts    int      `json:"mounts"`
	Notes     []string `json:"notes"`
}

var mover struct {
	mu  sync.Mutex
	now Move
}

func (a *App) Move() Move {
	mover.mu.Lock()
	defer mover.mu.Unlock()
	m := mover.now
	m.Stations = slices.Clone(m.Stations)
	return m
}

func moved(fn func(m *Move)) { mover.mu.Lock(); defer mover.mu.Unlock(); fn(&mover.now) }

// MoveFromAzuraCast reads a backup as it arrives. When it returns without errors, the rest goes on by itself: see Move.
func (a *App) MoveFromAzuraCast(r io.Reader, by *model.User) error {
	busy := false
	moved(func(m *Move) {
		if busy = m.Running; !busy {
			*m = Move{Running: true, Step: "files", Stations: []MovedStation{}}
		}
	})
	if busy {
		return i18n.Err("a_move_is_already_under_way")
	}
	dir, err := os.MkdirTemp(a.Path("tmp"), "azuracast-")
	if err == nil {
		err = unpack(r, dir)
	}
	var db dump
	if err == nil {
		db, err = readDump(filepath.Join(dir, "db.sql"))
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		moved(func(m *Move) { m.Running, m.Error = false, i18n.Pack(err) })
		return err
	}
	go func() {
		defer caught("azuracast")
		defer os.RemoveAll(dir)
		err := a.settle(a.ctx, db, dir, by)
		moved(func(m *Move) {
			if m.Running = false; err != nil {
				m.Error = i18n.Pack(err)
			}
		})
		if err != nil {
			slog.Error("moving from AzuraCast", "error", err)
		}
	}()
	return nil
}

var errNotAzura = i18n.Err("this_is_not_an_azuracast_backup")

// unpack takes out of a backup the dump and the files of the stations. All three formats of AzuraCast are fine.
func unpack(r io.Reader, dir string) error {
	b := bufio.NewReaderSize(r, 1<<20)
	head, _ := b.Peek(262)
	switch {
	case bytes.HasPrefix(head, []byte("PK")): // the list of the files is at the end: it must be here in full
		f, err := os.Create(filepath.Join(dir, "backup.zip"))
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		n, err := io.Copy(f, &careful{Reader: b, free: func() uint64 { return freeAt(dir) }})
		if err != nil {
			return brokenBackup(err)
		}
		z, err := zip.NewReader(f, n)
		if err != nil {
			return errNotAzura
		}
		for _, e := range z.File {
			if !e.Mode().IsRegular() {
				continue
			}
			if err := func() error {
				in, err := e.Open()
				if err != nil {
					return err
				}
				defer in.Close()
				return keep(dir, e.Name, e.Modified, in)
			}(); err != nil {
				return brokenBackup(err)
			}
		}
		return nil
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		z, err := gzip.NewReader(b)
		if err != nil {
			return errNotAzura
		}
		return untar(z, dir)
	case bytes.HasPrefix(head, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		z, err := zstd.NewReader(b)
		if err != nil {
			return errNotAzura
		}
		defer z.Close()
		return untar(z, dir)
	case len(head) == 262 && string(head[257:262]) == "ustar":
		return untar(b, dir)
	}
	return errNotAzura
}

func untar(r io.Reader, dir string) error {
	for t := tar.NewReader(r); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return brokenBackup(err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := keep(dir, h.Name, h.ModTime, t); err != nil {
			return brokenBackup(err)
		}
	}
}

func brokenBackup(err error) error {
	var m *i18n.Message
	if errors.As(err, &m) {
		return err
	}
	slog.Warn("backup of AzuraCast", "error", err)
	if strings.Contains(err.Error(), "no space left") {
		return i18n.Err("the_disk_is_full")
	}
	return i18n.Err("the_backup_is_damaged_or_incomplete")
}

// careful stops before the disk is full: the database needs it too, and without room to write it stops together with the radio.
type careful struct {
	io.Reader
	free func() uint64
	left int64 // to the next look
}

func (c *careful) Read(b []byte) (int, error) {
	if c.left <= 0 {
		if c.free() < backupRoom {
			return 0, i18n.Err("the_disk_is_full")
		}
		c.left = backupRoom / 4
	}
	n, err := c.Reader.Read(b)
	c.left -= int64(n)
	return n, err
}

// keep writes one file of the archive, if it is of any use. Names come from outside: they must stay inside the folder.
func keep(dir, name string, at time.Time, r io.Reader) error {
	name = strings.TrimLeft(path.Clean("/"+strings.ReplaceAll(name, `\`, "/")), "/")
	to := filepath.Join(dir, "files", filepath.FromSlash(name))
	switch {
	case path.Base(name) == "db.sql" && !strings.Contains(name, "/stations/"):
		to = filepath.Join(dir, "db.sql")
	case !filepath.IsLocal(name), strings.HasPrefix(name, "var/azuracast/storage/"), strings.Contains(name, "/recordings/"), strings.Contains(name, "/podcasts/"):
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, &careful{Reader: r, free: func() uint64 { return freeAt(dir) }})
	if e := f.Close(); err == nil {
		err = e
	}
	if at.Before(time.Now().Add(-time.Hour)) && at.Year() > 1980 {
		_ = os.Chtimes(to, at, at)
	} else { // a file just written waits for the next round: this one is complete
		old := time.Now().Add(-time.Hour)
		_ = os.Chtimes(to, old, old)
	}
	moved(func(m *Move) { m.Files++; m.Bytes += n })
	return err
}

// ---------------------------------------------------------------- the dump

type (
	row  map[string]string // only the columns that are not NULL
	dump map[string][]row
)

func (r row) num(k string) int       { n, _ := strconv.ParseFloat(r[k], 64); return int(n) }
func (r row) float(k string) float64 { n, _ := strconv.ParseFloat(r[k], 64); return n }
func (r row) yes(k string) bool      { return r.num(k) != 0 }

// tables of AzuraCast that matter here. The history of years of tracks and listeners is skipped without reading it.
var azuraTables = []string{"station", "storage_location", "station_media", "station_playlists", "station_playlist_media", "station_playlist_folders", "station_schedules", "station_streamers", "station_mounts", "station_hls_streams"}

// readDump understands what mariadb-dump writes: CREATE TABLE with the names of the columns, then INSERT with the rows.
func readDump(file string) (dump, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, errNotAzura
	}
	defer f.Close()
	d, cols := dump{}, map[string][]string{}
	r := bufio.NewReaderSize(f, 1<<20)
	table := ""
	for {
		head, err := r.Peek(4096)
		if len(head) == 0 {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		if s := string(head); strings.HasPrefix(s, "INSERT INTO `") {
			name, rest, _ := strings.Cut(s[len("INSERT INTO `"):], "`")
			if before, _, ok := strings.Cut(rest, "VALUES"); ok && slices.Contains(azuraTables, name) {
				names := cols[name]
				if strings.Contains(before, "(") {
					names = nil
					for i, c := range strings.Split(before, "`") {
						if i%2 == 1 {
							names = append(names, c)
						}
					}
				}
				_, _ = r.Discard(strings.Index(s, "VALUES") + len("VALUES"))
				rows, err := readRows(r, names)
				if err != nil {
					return nil, brokenBackup(err)
				}
				d[name] = append(d[name], rows...)
				continue
			}
		}
		line, err := r.ReadSlice('\n')
		switch s := string(line[:min(len(line), 200)]); {
		case strings.HasPrefix(s, "CREATE TABLE `"):
			table, _, _ = strings.Cut(s[len("CREATE TABLE `"):], "`")
			cols[table] = nil
		case strings.HasPrefix(s, "  `") && table != "":
			c, _, _ := strings.Cut(s[3:], "`")
			cols[table] = append(cols[table], c)
		case strings.HasPrefix(s, ")"):
			table = ""
		}
		for errors.Is(err, bufio.ErrBufferFull) { // the rest of a line that does not matter
			_, err = r.ReadSlice('\n')
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
	}
	if len(d["station"]) == 0 {
		return nil, errNotAzura
	}
	return d, nil
}

// readRows reads (1,'text',NULL),(…); up to the semicolon.
func readRows(r *bufio.Reader, cols []string) ([]row, error) {
	var out []row
	var cur row
	var v []byte
	n, text, in := 0, false, false
	put := func() {
		if n < len(cols) && (text || string(v) != "NULL") {
			cur[cols[n]] = Clean(string(v))
		}
		n, v, text = n+1, v[:0], false
	}
	for {
		c, err := r.ReadByte()
		if err != nil {
			return out, io.ErrUnexpectedEOF
		}
		switch {
		case !in && c == '(':
			in, cur, n, v = true, row{}, 0, v[:0]
		case !in && c == ';':
			return out, nil
		case !in:
		case c == '\'':
			text = true
			for {
				if c, err = r.ReadByte(); err != nil {
					return out, io.ErrUnexpectedEOF
				}
				if c == '\\' {
					if c, err = r.ReadByte(); err != nil {
						return out, io.ErrUnexpectedEOF
					}
					if x, ok := map[byte]byte{'n': '\n', 'r': '\r', 't': '\t', '0': 0, 'Z': 26, 'b': '\b'}[c]; ok {
						c = x
					}
					v = append(v, c)
					continue
				}
				if c == '\'' {
					if next, _ := r.Peek(1); len(next) == 1 && next[0] == '\'' {
						_, _ = r.ReadByte()
						v = append(v, '\'')
						continue
					}
					break
				}
				v = append(v, c)
			}
		case c == ',':
			put()
		case c == ')':
			put()
			out, in = append(out, cur), false
		case c != ' ' && c != '\n' && c != '\r':
			v = append(v, c)
		}
	}
}

// ---------------------------------------------------------------- putting everything in its place

func (a *App) settle(ctx context.Context, db dump, dir string, by *model.User) error {
	places := map[int]row{}
	for _, l := range db["storage_location"] {
		places[l.num("id")] = l
	}
	stores := map[int]uint{} // two stations may share the music there: they do here too
	for _, s := range db["station"] {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := a.moveStation(db, s, places[s.num("media_storage_location_id")], dir, stores, by); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) moveStation(db dump, s, place row, dir string, stores map[int]uint, by *model.User) error {
	of := func(table string) (out []row) {
		for _, r := range db[table] {
			if r["station_id"] == s["id"] {
				out = append(out, r)
			}
		}
		return out
	}
	res := MovedStation{Name: cmp.Or(s["name"], "AzuraCast"), Notes: []string{}}
	note := func(id string, args ...any) { res.Notes = append(res.Notes, i18n.Note(id, args...)) }

	st := &model.Station{Name: res.Name, Description: s["description"], Genre: s["genre"], URL: s["url"], Timezone: s["timezone"], IsEnabled: s["is_enabled"] == "" || s.yes("is_enabled"), // one that was off stays off

		EnablePublicPage: s.yes("enable_public_page"), EnableRequests: s.yes("enable_requests"), RequestDelay: s.num("request_delay"), RequestThreshold: s.num("request_threshold"),
		EnableStreamers: s.yes("enable_streamers"), EnableHLS: s.yes("enable_hls"), EnableOnDemand: s.yes("enable_on_demand"), EnableOnDemandDownload: s.yes("enable_on_demand_download"),
		HistoryItems: min(s.num("api_history_items"), 50), DisconnectBan: max(s.num("disconnect_deactivate_streamer"), 60), Broadcast: model.DefaultBroadcast(), Branding: model.Branding{Accent: "#e4572e"},
		MediaStorageID: stores[s.num("media_storage_location_id")]}
	var conf map[string]any
	_ = json.Unmarshal([]byte(s["backend_config"]), &conf)
	if v, ok := conf["crossfade"].(float64); ok && v >= 0 && v <= 15 {
		st.Broadcast.CrossfadeSeconds = v
	}
	if v, ok := conf["duplicate_prevention_time_range"].(float64); ok && v >= 0 {
		st.Broadcast.DuplicateWindow = int(v)
	}
	if v, ok := conf["record_streams"].(bool); ok {
		st.Broadcast.RecordStreams = v
	}
	for k, v := range conf {
		if t, _ := v.(string); strings.HasPrefix(k, "custom_config") && strings.TrimSpace(t) != "" {
			note("your_liquidsoap_code_was_not_moved")
			break
		}
	}
	st.ShortName = a.freeShortName(cmp.Or(Slug(s["short_name"]), Slug(st.Name), "radio"))
	if err := a.CreateStation(st); err != nil {
		return err
	}
	a.Audit(by, "create", "station", utoa(st.ID), st.Name, st.ID, nil)
	res.ID = st.ID
	a.DB.Where("station_id = ?", st.ID).Delete(&model.Playlist{}) // its own come in a moment

	moved(func(m *Move) { m.Step = "music" })
	media, err := a.moveMusic(db, s, place, st, dir, stores, &res)
	if err != nil {
		return err
	}
	moved(func(m *Move) { m.Step = "stations" })
	slots := func(col, id string) (out []model.ScheduleItem) {
		for _, x := range db["station_schedules"] {
			if x[col] != id {
				continue
			}
			it := model.ScheduleItem{StartTime: x.num("start_time"), EndTime: x.num("end_time"), StartDate: x["start_date"], EndDate: x["end_date"], LoopOnce: x.yes("loop_once"), Days: []int{}}
			for _, d := range strings.Split(x["days"], ",") {
				if n, err := strconv.Atoi(strings.TrimSpace(d)); err == nil && n >= 1 && n <= 7 {
					it.Days = append(it.Days, n)
				}
			}
			out = append(out, it)
		}
		res.Slots += len(out)
		return out
	}
	a.movePlaylists(db, of("station_playlists"), st, media, slots, &res, note)
	lost := 0
	for _, d := range of("station_streamers") {
		x := &model.Streamer{StationID: st.ID, Username: d["streamer_username"], DisplayName: d["display_name"], Comments: d["comments"], IsActive: d.yes("is_active"), EnforceSchedule: d.yes("enforce_schedule"),
			Schedule: slots("streamer_id", d["id"]), PasswordHash: foreignHash(d["streamer_password"])}
		if x.PasswordHash == "" {
			x.PasswordHash = HashPassword(Token(18))
			lost++
		}
		if err := a.DB.Create(x).Error; err == nil {
			res.DJs++
		}
	}
	if lost > 0 {
		note("djs_who_need_a_new_password_n", "n", lost)
	}
	a.moveMounts(of("station_mounts"), of("station_hls_streams"), st, &res)
	a.Engine(st.ID).Reload()
	moved(func(m *Move) { m.Stations = append(m.Stations, res) })
	return nil
}

// musicOf is the folder of the backup with the music of a place. Nothing if it was in a storage outside: its files are not in the backup, and
// without a folder of its own it would take the music of all the others.
func musicOf(place row, dir string) string {
	p := strings.TrimLeft(path.Clean("/"+place["path"]), "/")
	if p == "" || cmp.Or(place["adapter"], "local") != "local" {
		return ""
	}
	return filepath.Join(dir, "files", filepath.FromSlash(p))
}

// moveMusic brings the files and returns the tracks, by the number they had there.
func (a *App) moveMusic(db dump, s, place row, st *model.Station, dir string, stores map[int]uint, res *MovedStation) (map[int]uint, error) {
	there := s.num("media_storage_location_id")
	if stores[there] == 0 {
		stores[there] = st.MediaStorageID
		d, err := a.Driver(st.MediaStorageID)
		if err != nil {
			return nil, err
		}
		from := musicOf(place, dir)
		err = filepath.WalkDir(from, func(p string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil //nolint:nilerr // no music in the backup
			}
			rel, err := filepath.Rel(from, p)
			if err != nil || strings.HasPrefix(rel, ".") {
				return nil //nolint:nilerr // covers and other files AzuraCast makes by itself
			}
			if fi, err := e.Info(); err == nil && d.IsLocal() && !a.HasRoom(fi.Size()) {
				return i18n.Err("the_disk_is_full")
			}
			return d.Put(filepath.ToSlash(rel), p)
		})
		if err != nil {
			return nil, brokenBackup(err)
		}
		for { // the scan of a new station may be going on: it began before these files were there
			_, err := a.syncStorage(st.MediaStorageID, true)
			if err == nil {
				break
			}
			if !errors.Is(err, errBusy) {
				return nil, err
			}
			select {
			case <-a.ctx.Done():
				return nil, a.ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
	var list []model.Media
	a.DB.Where("storage_id = ?", st.MediaStorageID).Find(&list)
	byPath := map[string]*model.Media{}
	for i := range list {
		byPath[list[i].Path] = &list[i]
	}
	out := map[int]uint{}
	for _, r := range db["station_media"] {
		if r["storage_location_id"] != s["media_storage_location_id"] {
			continue
		}
		m := byPath[strings.TrimLeft(r["path"], "/")]
		if m == nil {
			res.Missing++
			continue
		}
		out[r.num("id")] = m.ID
		old := *m
		m.Title, m.Artist = cmp.Or(r["title"], m.Title), cmp.Or(r["artist"], m.Artist)
		m.Album, m.Genre, m.ISRC, m.Lyrics = cmp.Or(r["album"], m.Album), cmp.Or(r["genre"], m.Genre), cmp.Or(r["isrc"], m.ISRC), cmp.Or(r["lyrics"], m.Lyrics)
		Credit(&old, m)
		m.SongID = SongID(m.Artist, m.Title)
		var x map[string]any
		_ = json.Unmarshal([]byte(r["extra_metadata"]), &x)
		for k, to := range map[string]**float64{"amplify": &m.Amplify, "cue_in": &m.CueIn, "cue_out": &m.CueOut, "fade_in": &m.FadeIn, "fade_out": &m.FadeOut, "cross_start_next": &m.StartNext} {
			if v, ok := number(cmp.Or(x[k], x["liq_"+k])); ok {
				*to = &v
			}
		}
		if err := a.DB.Model(m).Select("title", "artist", "artists", "album", "genre", "isrc", "lyrics", "song_id", "amplify", "cue_in", "cue_out", "fade_in", "fade_out", "start_next").Updates(m).Error; err != nil {
			slog.Warn("moving from AzuraCast", "track", m.Path, "error", err)
		}
	}
	res.Tracks = len(out)
	return out, nil
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(x), " dB"), 64)
		return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	return 0, false
}

var azuraColors = []string{"#2f6f73", "#b4552d", "#5b6abf", "#8a5a9e", "#3f7d4e", "#b0842a", "#a8445c", "#4a7796"}

func (a *App) movePlaylists(db dump, rows []row, st *model.Station, media map[int]uint, slots func(col, id string) []model.ScheduleItem, res *MovedStation, note func(string, ...any)) {
	kinds := map[string]string{"default": model.PlaylistDefault, "once_per_x_songs": model.PlaylistPerSongs, "once_per_x_minutes": model.PlaylistPerMinutes, "once_per_hour": model.PlaylistPerHour, "custom": model.PlaylistAdvanced}
	orders := map[string]string{"shuffle": model.OrderShuffle, "random": model.OrderRandom, "sequential": model.OrderSequential}
	groups := 0
	for i, r := range rows {
		p := &model.Playlist{StationID: st.ID, Name: r["name"], Description: r["description"], Color: azuraColors[i%len(azuraColors)], IsEnabled: r.yes("is_enabled"), Type: cmp.Or(kinds[r["type"]], model.PlaylistDefault),
			Source: model.SourceSongs, Order: cmp.Or(orders[cmp.Or(r["playback_order"], r["order"])], model.OrderShuffle), Weight: min(max(r.num("weight"), 1), 25), PerSongs: r.num("play_per_songs"), PerMinutes: r.num("play_per_minutes"),
			PerHourMinute: r.num("play_per_hour_minute"), IsJingle: r.yes("is_jingle"), AvoidDuplicates: r.yes("avoid_duplicates"), Interrupt: strings.Contains(r["backend_options"], "interrupt"), InRequests: r.yes("include_in_requests"),
			InOnDemand: r.yes("include_in_on_demand"), CreatedAt: time.Now(), Schedule: slots("playlist_id", r["id"])}
		switch r["source"] {
		case "songs", "":
		case "remote_url":
			p.Source, p.RemoteURL, p.RemoteType, p.RemoteBuffer = model.SourceRemote, a.movedAddress(r["remote_url"]), "stream", min(max(r.float("remote_timeout"), 1), 60)
			p.IsEnabled = p.IsEnabled && p.RemoteURL != ""
			if r["remote_type"] == "playlist" {
				p.RemoteType = "playlist"
			}
		default: // groups of playlists work in another way here
			p.IsEnabled = false
			groups++
		}
		for _, f := range db["station_playlist_folders"] {
			if f["playlist_id"] == r["id"] {
				p.Folders = append(p.Folders, model.PlaylistFolder{Path: storage.Clean(f["path"])})
			}
		}
		if err := a.DB.Create(p).Error; err != nil {
			slog.Warn("moving from AzuraCast", "playlist", p.Name, "error", err)
			continue
		}
		res.Playlists++
		var in []row
		for _, x := range db["station_playlist_media"] {
			if x["playlist_id"] == r["id"] && media[x.num("media_id")] != 0 {
				in = append(in, x)
			}
		}
		slices.SortStableFunc(in, func(x, y row) int { return cmp.Compare(x.num("weight"), y.num("weight")) })
		for _, folder := range []bool{false, true} {
			var ids []uint
			for _, x := range in {
				if (x["folder_id"] != "") == folder {
					ids = append(ids, media[x.num("media_id")])
				}
			}
			if len(ids) > 0 {
				a.AddToPlaylist(p.ID, ids, folder)
			}
		}
		for _, f := range p.Folders {
			a.SyncFolder(st.MediaStorageID, p.ID, f.Path)
		}
	}
	if groups > 0 {
		note("groups_of_playlists_are_off_n", "n", groups)
	}
}

// MountName is what a stream can be called: it ends up in addresses and in the configuration of the audio engine.
var MountName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,60}$`)

// movedAddress is an address of AzuraCast, if it is one that could be written here too.
func (a *App) movedAddress(s string) string {
	s = strings.TrimSpace(s)
	if u, err := url.Parse(s); err != nil || u.Scheme != "http" && u.Scheme != "https" || a.CheckAddress(s) != nil {
		return ""
	}
	return s
}

func (a *App) moveMounts(mounts, hls []row, st *model.Station, res *MovedStation) {
	formats := map[string]string{"mp3": "mp3", "ogg": "ogg", "aac": "aac", "opus": "opus", "flac": "flac"}
	var list []model.Mount
	for _, m := range mounts {
		f := formats[m["autodj_format"]]
		name := strings.Trim(m["name"], "/")
		if f == "" || !MountName.MatchString(name) || !m.yes("enable_autodj") {
			continue
		}
		list = append(list, model.Mount{StationID: st.ID, Name: name, DisplayName: m["display_name"], IsDefault: m.yes("is_default"), IsVisible: m.yes("is_visible_on_public_pages"), Format: f, Bitrate: model.Bitrate(f, m.num("autodj_bitrate")),
			RelayURL: a.movedAddress(m["relay_url"]), CustomURL: a.movedAddress(m["custom_listen_url"]), MaxListenerHours: m.num("max_listener_duration") / 3600})
	}
	if len(list) > 0 { // the addresses people already have in their players
		a.DB.Where("station_id = ?", st.ID).Delete(&model.Mount{})
		if a.DB.Create(&list).Error == nil {
			res.Mounts = len(list)
		}
	}
	var hs []model.HlsStream
	for _, h := range hls {
		if name := strings.ReplaceAll(Slug(h["name"]), "-", "_"); h.num("bitrate") > 0 && name != "" && name != "live" {
			hs = append(hs, model.HlsStream{StationID: st.ID, Name: name, Format: "aac", Bitrate: min(max(h.num("bitrate"), 24), 320)})
		}
	}
	if len(hs) > 0 {
		a.DB.Where("station_id = ?", st.ID).Delete(&model.HlsStream{})
		a.DB.Create(&hs)
	}
}

// foreignHash turns the password of a DJ as PHP keeps it ($argon2id$v=19$m=65536,t=4,p=1$salt$hash) into ours: the
// recipe is the same, so nobody has to change it. Empty when it was made in another way.
func foreignHash(h string) string {
	f := strings.Split(h, "$")
	if len(f) != 6 || f[1] != "argon2id" || f[2] != "v=19" {
		return ""
	}
	v := map[string]int{}
	for _, x := range strings.Split(f[3], ",") {
		k, n, _ := strings.Cut(x, "=")
		v[k], _ = strconv.Atoi(n)
	}
	if v["m"] < 8 || v["m"] > 256<<10 || v["t"] < 1 || v["t"] > 20 || v["p"] < 1 || v["p"] > 16 || len(f[4]) < 8 || len(f[5]) < 16 {
		return ""
	}
	return strings.Join([]string{"argon2id", strconv.Itoa(v["t"]), strconv.Itoa(v["m"]), strconv.Itoa(v["p"]), f[4], f[5]}, "$")
}
