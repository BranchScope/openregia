package elsewhere

import (
	"cmp"
	"os"
	"slices"
	"strings"

	"openregia/internal/i18n"
)

// Mixxx keeps everything in mixxxdb.sqlite: res/schema.xml in its source says what is where. A position is counted in samples of two
// channels (src/library/dao/cuedao.cpp), whatever the file has.

var mixxxTables = map[string][]string{
	"library":         {"id", "artist", "title", "location", "duration", "samplerate", "mixxx_deleted"},
	"track_locations": {"id", "location", "fs_deleted"},
	"playlists":       {"id", "name", "hidden"},
	"playlisttracks":  {"playlist_id", "track_id", "position"},
	"crates":          {"id", "name", "autodj_source"},
	"crate_tracks":    {"crate_id", "track_id"},
	"cues":            {"track_id", "type", "position", "length"},
}

// kinds of cue: src/track/cueinfo.h
const (
	cueMain  = 2
	cueIntro = 6
	cueOutro = 7
	cueSound = 8 // from the first sound to the last one
)

func readMixxx(name string) (*Found, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	db, err := openSQLite(f, st.Size())
	if err != nil {
		return nil, i18n.Err("the_file_of_mixxx_is_damaged")
	}
	d, err := db.tables(mixxxTables)
	if err != nil {
		return nil, i18n.Err("the_file_of_mixxx_is_damaged")
	}
	if d["library"] == nil || d["track_locations"] == nil {
		return nil, i18n.Err("this_is_not_the_file_of_mixxx")
	}
	out := &Found{Program: "Mixxx"}
	where := map[string]string{}
	for _, r := range d["track_locations"] {
		where[r["id"]] = r["location"]
	}
	rate, index := map[string]float64{}, map[string]int{}
	for _, r := range d["library"] {
		if where[r["location"]] == "" {
			continue
		}
		index[r["id"]], rate[r["id"]] = len(out.Tracks), r.num("samplerate")
		out.Tracks = append(out.Tracks, Track{Path: where[r["location"]], Title: r["title"], Artist: r["artist"], Length: r.num("duration")})
	}
	type points struct{ main, in, out, next, first, last *float64 }
	cues := map[string]*points{}
	for _, r := range d["cues"] {
		hz := rate[r["track_id"]]
		if hz < 1000 {
			continue
		}
		p := cues[r["track_id"]]
		if p == nil {
			p = &points{}
			cues[r["track_id"]] = p
		}
		from := (*float64)(nil)
		if v := r.num("position"); r["position"] != "" && v >= 0 {
			from = seconds(v / 2 / hz)
		}
		to := (*float64)(nil)
		if l := r.num("length"); l > 0 {
			v := l / 2 / hz
			if from != nil {
				v += *from
			}
			to = seconds(v)
		}
		switch int(r.num("type")) {
		case cueMain:
			p.main = from
		case cueIntro:
			p.in = from
		case cueOutro: // the next track comes in while this one goes out
			p.next, p.out = from, to
		case cueSound:
			p.first, p.last = from, to
		}
	}
	for id, p := range cues {
		t := &out.Tracks[index[id]]
		t.CueIn, t.CueOut, t.StartNext = cmp.Or(p.in, p.first, p.main), cmp.Or(p.out, p.last), p.next
		if t.CueIn != nil && *t.CueIn == 0 {
			t.CueIn = nil
		}
	}
	add := func(name, kind string, on, ordered bool, ids []string) {
		l := List{Name: name, Kind: kind, On: on, Ordered: ordered}
		for _, id := range ids {
			if i, ok := index[id]; ok {
				l.Tracks = append(l.Tracks, i)
			}
		}
		if strings.TrimSpace(name) != "" {
			out.Lists = append(out.Lists, l)
		}
	}
	in := map[string][]row{}
	for _, r := range d["playlisttracks"] {
		in[r["playlist_id"]] = append(in[r["playlist_id"]], r)
	}
	for _, r := range d["playlists"] {
		if r.num("hidden") != 0 { // what was played each day, and the queue of the automatic DJ
			continue
		}
		l := in[r["id"]]
		slices.SortStableFunc(l, func(a, b row) int { return cmp.Compare(a.num("position"), b.num("position")) })
		ids := make([]string, len(l))
		for i, x := range l {
			ids[i] = x["track_id"]
		}
		add(r["name"], "playlist", false, true, ids)
	}
	crate := map[string][]string{}
	for _, r := range d["crate_tracks"] {
		crate[r["crate_id"]] = append(crate[r["crate_id"]], r["track_id"])
	}
	for _, r := range d["crates"] {
		auto := r.num("autodj_source") != 0
		kind := "crate"
		if auto {
			kind = "autodj"
		}
		add(r["name"], kind, auto, false, crate[r["id"]])
	}
	out.note(i18n.Note("mixxx_has_no_schedule"))
	return out, nil
}
