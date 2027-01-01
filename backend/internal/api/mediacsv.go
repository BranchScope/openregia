package api

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

var csvText = []string{"title", "artist", "album", "genre", "year", "isrc", "label", "composer", "lyrics"}

var csvNum = []string{"amplify", "cue_in", "cue_out", "fade_in", "fade_out", "start_next"}

func mediaText(m *model.Media) map[string]*string {
	return map[string]*string{"title": &m.Title, "artist": &m.Artist, "album": &m.Album, "genre": &m.Genre, "year": &m.Year, "isrc": &m.ISRC, "label": &m.Label, "composer": &m.Composer, "lyrics": &m.Lyrics}
}

func mediaNum(m *model.Media) map[string]**float64 {
	return map[string]**float64{"amplify": &m.Amplify, "cue_in": &m.CueIn, "cue_out": &m.CueOut, "fade_in": &m.FadeIn, "fade_out": &m.FadeOut, "start_next": &m.StartNext}
}

func exportMedia(c *Ctx) error {
	var fields []model.CustomField
	c.DB.Order("id").Find(&fields)
	head := append(append([]string{"id", "path"}, csvText...), "artists")
	head = append(head, csvNum...)
	for _, f := range fields {
		head = append(head, "field:"+f.ShortName)
	}
	head = append(head, "length", "playlists")
	return c.CSV("music-"+c.Station.ShortName+".csv", head, func(add func(...any)) {
		for after := ""; ; { // FindInBatches goes on from the last id, which is not the order of the paths
			var ms []model.Media
			if c.DB.Where("storage_id = ? AND path > ?", c.Station.MediaStorageID, after).Order("path").Limit(500).Find(&ms); len(ms) == 0 {
				return
			}
			after = ms[len(ms)-1].Path
			for _, m := range c.withPlaylists(ms) {
				row := []any{m.UniqueID, m.Path}
				tx, nm := mediaText(&m), mediaNum(&m)
				for _, k := range csvText {
					row = append(row, *tx[k])
				}
				row = append(row, strings.Join(m.Artists, "; "))
				for _, k := range csvNum {
					if v := *nm[k]; v != nil {
						row = append(row, strconv.FormatFloat(*v, 'f', -1, 64))
					} else {
						row = append(row, "")
					}
				}
				for _, f := range fields {
					row = append(row, m.Custom[f.ShortName])
				}
				var pl []string
				for _, p := range m.Playlists {
					pl = append(pl, p.Name)
				}
				add(append(row, fmt.Sprintf("%.2f", m.Length), strings.Join(pl, "|"))...)
			}
		}
	})
}

func cutField(column string) (string, bool) {
	if f, ok := strings.CutPrefix(column, "field:"); ok {
		return f, true
	}
	return strings.CutPrefix(column, "campo:") // files exported by version 1.0
}

// csvColumns finds the columns by name, also as our own export writes them: in the language of whoever made the file. In
// some of them artist and artists are the same word: the first column is the artist.
func csvColumns(head []string, lang string) (best map[string]int) {
	most := -1
	for _, l := range append([]string{lang}, i18n.Languages()...) {
		col, n := map[string]int{}, 0
		for i, h := range head {
			h = strings.ToLower(strings.TrimSpace(h))
			for _, k := range slices.Concat(csvText, []string{"artists"}, csvNum) {
				if _, taken := col[k]; !taken && (h == k || h == strings.ToLower(i18n.T(l, k))) {
					h = k
					n++
					break
				}
			}
			col[h] = i
		}
		if n > most {
			best, most = col, n
		}
	}
	return best
}

// importMedia updates only the columns present in the file; empty cells clear the value
// only with ?empty=1, so an incomplete CSV does not wipe the track details.
func importMedia(c *Ctx) error {
	b, err := io.ReadAll(io.LimitReader(c.R.Body, 64<<20))
	if err != nil {
		return err
	}
	txt := strings.TrimPrefix(string(b), "\uFEFF")
	r := csv.NewReader(strings.NewReader(txt))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	line, _, _ := strings.Cut(txt, "\n")
	if strings.Count(line, ";") > strings.Count(line, ",") {
		r.Comma = ';'
	} else if strings.Count(line, "\t") > strings.Count(line, ",") {
		r.Comma = '\t'
	}
	head, err := r.Read()
	if err != nil {
		return bad("the_csv_file_is_empty")
	}
	col := csvColumns(head, c.Lang())
	_, hasID := col["id"]
	_, hasPath := col["path"]
	if !hasID && !hasPath {
		return bad("the_csv_needs_an_id")
	}
	empty := c.Q("empty") == "1"
	updated, same, missing := 0, 0, []string{}
	defer func() { // also when it stops at a wrong row: the ones before are in
		if updated > 0 {
			c.App.StorageChanged(c.Station.MediaStorageID)
			c.Audit("update", "track", "", i18n.Note("csv_import_n_tracks", "n", updated), nil)
		}
	}()
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return bad("unreadable_row_in_the_csv_error", "error", err)
		}
		get := func(k string) (string, bool) {
			i, ok := col[k]
			if !ok || i >= len(row) {
				return "", false
			}
			v := strings.TrimSpace(row[i])
			if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) { // added by our own export
				v = v[1:]
			}
			return v, v != "" || empty
		}
		var m model.Media
		id, _ := get("id")
		p, _ := get("path")
		err = gorm.ErrRecordNotFound
		if id != "" {
			err = c.DB.Where("storage_id = ? AND unique_id = ?", c.Station.MediaStorageID, id).First(&m).Error
		}
		if err != nil && p != "" {
			err = c.DB.Where("storage_id = ? AND path = ?", c.Station.MediaStorageID, storage.Clean(p)).First(&m).Error
		}
		if err != nil {
			if len(missing) < 100 {
				missing = append(missing, cmp.Or(p, id))
			}
			continue
		}
		before := toMap(&m)
		old := m
		for k, dst := range mediaText(&m) {
			if v, ok := get(k); ok {
				*dst = v
			}
		}
		if v, ok := get("artists"); ok {
			m.Artists = core.SplitArtists(v)
		}
		core.Credit(&old, &m)
		for k, dst := range mediaNum(&m) {
			if v, ok := get(k); ok {
				if v == "" {
					*dst = nil
				} else if f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err == nil {
					*dst = &f
				}
			}
		}
		if m.Custom == nil {
			m.Custom = map[string]string{}
		}
		for h := range col {
			if f, ok := cutField(h); ok {
				if v, ok := get(h); ok {
					m.Custom[f] = v
				}
			}
		}
		if len(diff(before, toMap(&m))) == 0 {
			same++
			continue
		}
		if err := checkCues(&m); err != nil {
			return bad("file_error", "file", m.Path, "error", err)
		}
		m.SongID = core.SongID(m.Artist, m.Title)
		if err := c.DB.Save(&m).Error; err != nil {
			return err
		}
		if tagsChanged(&old, &m) {
			c.writeTags(&m, false)
		}
		updated++
	}
	return c.JSON(map[string]any{"updated": updated, "unchanged": same, "missing": missing})
}
