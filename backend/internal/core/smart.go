package core

import (
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Playlists that fill by themselves: a few rules on what the tracks are, and on how they are doing.

const MaxRules = 20

type smartField struct {
	sql  string
	kind string // text, number, bool
}

// what each rule looks at. ? stands for the station.
var smartFields = map[string]smartField{
	"title":     {"m.title", "text"},
	"artist":    {"m.artist", "text"},
	"album":     {"m.album", "text"},
	"genre":     {"m.genre", "text"},
	"label":     {"m.label", "text"},
	"folder":    {"m.path", "text"},
	"year":      {"nullif(substring(m.year from '[0-9]{4}'), '')::numeric", "number"},
	"minutes":   {"m.length / 60", "number"},
	"bpm":       {"nullif(m.bpm, 0)", "number"},
	"added":     {"extract(epoch FROM now() - m.uploaded_at) / 86400", "number"}, // days ago
	"played":    {"coalesce((SELECT extract(epoch FROM now() - max(h.started_at)) / 86400 FROM song_histories h WHERE h.station_id = ? AND h.media_id = m.id), 100000)", "number"},
	"plays":     {"(SELECT count(*) FROM song_histories h WHERE h.station_id = ? AND h.media_id = m.id AND h.started_at > now() - interval '30 days')", "number"},
	"likes":     {"(SELECT coalesce(sum(v.value), 0) FROM song_votes v WHERE v.station_id = ? AND v.song_id = m.song_id)", "number"},
	"has_video": {"m.has_video", "bool"},
}

var smartSorts = map[string]string{
	"newest": "m.uploaded_at DESC", "oldest": "m.uploaded_at",
	"liked":        "(SELECT coalesce(sum(v.value), 0) FROM song_votes v WHERE v.station_id = @station AND v.song_id = m.song_id) DESC",
	"most_played":  "(SELECT count(*) FROM song_histories h WHERE h.station_id = @station AND h.media_id = m.id AND h.started_at > now() - interval '30 days') DESC",
	"least_played": "(SELECT count(*) FROM song_histories h WHERE h.station_id = @station AND h.media_id = m.id AND h.started_at > now() - interval '30 days')",
}

// like makes a text safe inside a LIKE.
var likeText = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Like writes a text so that the database looks for it as it is.
func Like(s string) string { return likeText.Replace(s) }

// CheckSmart puts the rules in order, and refuses those that mean nothing.
func CheckSmart(r *model.SmartRules) error {
	if r.Rules == nil {
		r.Rules = []model.SmartRule{}
	}
	if !r.Enabled {
		return nil
	}
	if len(r.Rules) == 0 {
		return i18n.Err("add_at_least_one_rule")
	}
	if len(r.Rules) > MaxRules {
		return i18n.Err("too_many_rules")
	}
	r.Limit = max(0, min(r.Limit, 100_000))
	if _, ok := smartSorts[r.Sort]; !ok {
		r.Sort = "newest"
	}
	for i := range r.Rules {
		x := &r.Rules[i]
		f, ok := smartFields[x.Field]
		if !ok {
			return i18n.Err("a_rule_is_incomplete")
		}
		x.Value = strings.TrimSpace(short(x.Value, 200))
		switch f.kind {
		case "text":
			if !slices.Contains([]string{"is", "is_not", "contains", "not_contains"}, x.Op) || x.Value == "" {
				return i18n.Err("a_rule_is_incomplete")
			}
		case "number":
			v, err := strconv.ParseFloat(strings.ReplaceAll(x.Value, ",", "."), 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || !slices.Contains([]string{"is", "at_least", "at_most"}, x.Op) {
				return i18n.Err("a_rule_is_incomplete")
			}
			x.Value = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			if x.Op != "yes" && x.Op != "no" {
				return i18n.Err("a_rule_is_incomplete")
			}
		}
	}
	return nil
}

// smartQuery finds the tracks that follow the rules.
func (a *App) smartQuery(station, storage uint, r *model.SmartRules) *gorm.DB {
	q := a.DB.Table("media AS m").Where("m.storage_id = ? AND m.length > 0 AND m.path NOT LIKE ? AND m.path NOT LIKE ?", storage, VoiceDir+"/%", "Voci/%").
		Where("NOT EXISTS (SELECT 1 FROM playlist_media j JOIN playlists jp ON jp.id = j.playlist_id WHERE j.media_id = m.id AND jp.station_id = ? AND jp.is_jingle)", station)
	var parts []string
	var args []any
	for _, x := range r.Rules {
		f := smartFields[x.Field]
		sql := f.sql
		if strings.Contains(sql, "?") {
			args = append(args, station)
		}
		switch x.Op {
		case "is":
			if f.kind == "number" {
				v, _ := strconv.ParseFloat(x.Value, 64)
				sql, args = "round(("+sql+")::numeric) = round(?::numeric)", append(args, v)
			} else if x.Field == "folder" {
				sql, args = sql+" ILIKE ?", append(args, Like(strings.Trim(x.Value, "/"))+"/%")
			} else if x.Field == "genre" || x.Field == "artist" { // one of several
				sql, args = "("+sql+" ILIKE ? OR EXISTS (SELECT 1 FROM regexp_split_to_table("+sql+", '\\s*[,;/&]\\s*|\\s+feat\\.{0,1}\\s+') AS one WHERE one ILIKE ?))", append(args, Like(x.Value), Like(x.Value))
			} else {
				sql, args = sql+" ILIKE ?", append(args, Like(x.Value))
			}
		case "is_not":
			if x.Field == "folder" {
				sql, args = sql+" NOT ILIKE ?", append(args, Like(strings.Trim(x.Value, "/"))+"/%")
			} else {
				sql, args = sql+" NOT ILIKE ?", append(args, Like(x.Value))
			}
		case "contains":
			sql, args = sql+" ILIKE ?", append(args, "%"+Like(x.Value)+"%")
		case "not_contains":
			sql, args = sql+" NOT ILIKE ?", append(args, "%"+Like(x.Value)+"%")
		case "at_least", "at_most":
			v, _ := strconv.ParseFloat(x.Value, 64)
			op := " >= ?"
			if x.Op == "at_most" {
				op = " <= ?"
			}
			sql, args = "("+sql+")"+op, append(args, v)
		case "yes":
		case "no":
			sql = "NOT " + sql
		}
		parts = append(parts, "("+sql+")")
	}
	join := " AND "
	if r.Any {
		join = " OR "
	}
	if len(parts) > 0 {
		q = q.Where("("+strings.Join(parts, join)+")", args...)
	}
	if r.Limit > 0 {
		q = q.Order(gorm.Expr(strings.ReplaceAll(smartSorts[r.Sort], "@station", strconv.Itoa(int(station))) + ", m.id")).Limit(r.Limit)
	}
	return q
}

// SmartCount tells how many tracks follow some rules, with a few of them.
func (a *App) SmartCount(st *model.Station, r *model.SmartRules) (n int64, some []string, err error) {
	var ids []uint
	if err = a.smartQuery(st.ID, st.MediaStorageID, r).Pluck("m.id", &ids).Error; err != nil {
		return
	}
	var ms []model.Media
	a.DB.Select("title", "artist").Where("id IN ?", append(ids[:min(len(ids), 5):min(len(ids), 5)], 0)).Find(&ms)
	some = []string{}
	for _, m := range ms {
		some = append(some, songText(m.Artist, m.Title))
	}
	return int64(len(ids)), some, nil
}

// SyncSmart fills a playlist with the tracks that follow its rules, and takes out those that don't any more. What was
// added by hand stays.
func (a *App) SyncSmart(p *model.Playlist) (changed bool) {
	if !p.Smart.Enabled || p.Source != model.SourceSongs {
		return a.DB.Where("playlist_id = ? AND from_rules", p.ID).Delete(&model.PlaylistMedia{}).RowsAffected > 0
	}
	var st model.Station
	if a.DB.Select("id", "media_storage_id").First(&st, p.StationID).Error != nil {
		return false
	}
	var ids []uint
	if err := a.smartQuery(st.ID, st.MediaStorageID, &p.Smart).Pluck("m.id", &ids).Error; err != nil {
		slog.Warn("rules of a playlist not applied", "playlist", p.Name, "error", err)
		return false
	}
	var have []model.PlaylistMedia
	a.DB.Where("playlist_id = ?", p.ID).Find(&have)
	want, in := make(map[uint]bool, len(ids)), make(map[uint]bool, len(have))
	for _, id := range ids {
		want[id] = true
	}
	var gone, come []uint
	for _, x := range have {
		if in[x.MediaID] = true; x.FromRules && !want[x.MediaID] {
			gone = append(gone, x.ID)
		}
	}
	for _, id := range ids {
		if !in[id] {
			come = append(come, id)
		}
	}
	for part := range slices.Chunk(gone, 1000) {
		a.DB.Where("id IN ?", part).Delete(&model.PlaylistMedia{})
	}
	if a.AddToPlaylist(p.ID, come, false); len(come) > 0 {
		for part := range slices.Chunk(come, 1000) {
			a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND media_id IN ?", p.ID, part).Update("from_rules", true)
		}
	}
	return len(gone)+len(come) > 0
}

// smartLater does it once the music has stopped changing: a hundred uploads are one round.
func (a *App) smartLater() {
	a.smartSoon.mu.Lock()
	defer a.smartSoon.mu.Unlock()
	if t := a.smartSoon.t; t != nil {
		t.Reset(10 * time.Second)
		return
	}
	a.smartSoon.t = time.AfterFunc(10*time.Second, func() {
		if !a.Passive() {
			a.SyncSmarts()
		}
	})
}

// SyncSmarts does it for all of them, and measures what their rules or their mixes need.
func (a *App) SyncSmarts() {
	a.syncing.Lock()
	defer a.syncing.Unlock()
	var l []model.Playlist
	a.DB.Where("smart->>'enabled' = 'true' AND is_enabled").Find(&l)
	for i := range l {
		start := time.Now()
		if a.SyncSmart(&l[i]) {
			a.Engine(l[i].StationID).MarkDirty()
			a.Bus.Publish(l[i].StationID, "playlists", nil, false)
			slog.Info("playlist filled by its rules", "station", l[i].StationID, "playlist", l[i].Name, "took", time.Since(start).Round(time.Millisecond))
		}
	}
	a.MeasureMissing()
}
