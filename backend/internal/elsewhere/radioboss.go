package elsewhere

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
)

// RadioBOSS keeps its playlists in .m3u8 files and its times in a .sdl file: a section for each event, with a name and a value on each
// line. Nobody publishes what the names mean: these are the ones read by mixnetwork1959/BroadcastScheduler, which shows the same file.

var (
	plsFile = regexp.MustCompile(`(?i)^File(\d+)=(.+)$`)
	plsName = regexp.MustCompile(`(?i)^Title(\d+)=(.+)$`)
)

// readList reads an .m3u or a .pls.
func readList(text string) []Track {
	var out []Track
	title, length, names := "", 0.0, map[string]int{}
	add := func(p string) {
		t := Track{Path: strings.ReplaceAll(strings.TrimPrefix(p, "file://"), "\\", "/"), Length: max(length, 0)}
		t.Artist, t.Title = split(title)
		out = append(out, t)
		title, length = "", 0
	}
	for l := range strings.Lines(text) {
		l = strings.TrimSpace(l)
		if m := plsFile.FindStringSubmatch(l); m != nil {
			names[m[1]] = len(out)
			add(m[2])
		} else if m := plsName.FindStringSubmatch(l); m != nil {
			if i, ok := names[m[1]]; ok {
				out[i].Artist, out[i].Title = split(m[2])
			}
		} else if v, ok := strings.CutPrefix(l, "#EXTINF:"); ok {
			var head string
			head, title, _ = strings.Cut(v, ",")
			head, _, _ = strings.Cut(head, " ")
			length, _ = strconv.ParseFloat(head, 64)
		} else if l != "" && l[0] != '#' && l[0] != '[' && !plsLine.MatchString(l) {
			add(l)
		}
	}
	return out
}

var plsLine = regexp.MustCompile(`(?i)^(Length|NumberOfEntries|Version)\d*=`)

func split(s string) (artist, title string) {
	if a, t, ok := strings.Cut(s, " - "); ok {
		return strings.TrimSpace(a), strings.TrimSpace(t)
	}
	return "", strings.TrimSpace(s)
}

// soundFile are the endings of what an event can play by itself.
var soundFile = regexp.MustCompile(`(?i)\.(mp3|m4a|aac|ogg|opus|flac|wav|wma|mp2|aiff?|ape|wv)$`)

var listFile = regexp.MustCompile(`(?i)\.(m3u8?|pls)$`)

func base(p string) string { return path.Base(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")) }

func bare(p string) string { return strings.TrimSuffix(base(p), path.Ext(base(p))) }

func readLists(lists, times []File, now string) (*Found, error) {
	out := &Found{Program: "M3U"}
	if len(times) > 0 {
		out.Program = "RadioBOSS"
	}
	known, room := map[string]int{}, maxText
	for _, f := range lists {
		s, err := readText(f.Path, room)
		if err != nil {
			return nil, err
		}
		room -= len(s)
		l := List{Name: bare(f.Name), Kind: "playlist", Ordered: true}
		for _, t := range readList(s) {
			if strings.HasPrefix(strings.ToLower(t.Path), "http") {
				continue // a stream is not a track
			}
			l.Tracks = append(l.Tracks, len(out.Tracks))
			out.Tracks = append(out.Tracks, t)
		}
		known[strings.ToLower(base(f.Name))] = len(out.Lists)
		out.Lists = append(out.Lists, l)
	}
	for _, f := range times {
		s, err := readText(f.Path, room)
		if err != nil {
			return nil, err
		}
		room -= len(s)
		if err := out.events(readEvents(s), known, now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readEvents(text string) []row {
	var out []row
	for l := range strings.Lines(text) {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(strings.ToLower(l), "[event") {
			out = append(out, row{})
		} else if strings.HasPrefix(l, "[") {
			out = append(out, nil) // something else, until the next event
		} else if k, v, ok := strings.Cut(l, "="); ok && len(out) > 0 && out[len(out)-1] != nil {
			out[len(out)-1][strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return slices.DeleteFunc(out, func(r row) bool { return len(r) == 0 })
}

// events gives its times to each list. An event that plays one file becomes a list of that file.
func (f *Found) events(l []row, known map[string]int, now string) error {
	var commands, absent, yearly []string
	past, used := 0, map[int]bool{}
	for _, e := range l {
		file, name := e["filename"], cmp.Or(e["taskname"], bare(e["filename"]))
		on := e["enabledevent"] == "1"
		slots, minutes, left := when(e, now)
		switch {
		case left == "past":
			past++
			continue
		case left == "yearly":
			yearly = append(yearly, clip(name))
			continue
		case len(slots) == 0:
			continue
		}
		src := List{Kind: "event", Ordered: true, On: on, Cuts: e["immediately"] == "1"}
		i, here := known[strings.ToLower(base(file))]
		switch {
		case listFile.MatchString(file) && here:
			src.Name, src.Tracks = f.Lists[i].Name, f.Lists[i].Tracks
		case listFile.MatchString(file):
			absent = append(absent, clip(base(file)))
			continue
		case soundFile.MatchString(file):
			src.Name, src.Tracks = name, []int{len(f.Tracks)}
			f.Tracks = append(f.Tracks, Track{Path: strings.ReplaceAll(file, "\\", "/")})
		default:
			commands = append(commands, clip(cmp.Or(name, file)))
			continue
		}
		if minutes == nil { // once, at that time
			minutes = []int{-1}
		}
		for _, m := range minutes {
			x := src
			x.Slots = slices.Clone(slots)
			if m >= 0 {
				x.Hourly, x.Minute = true, m
				if len(minutes) > 1 {
					x.Name += " :" + strconv.Itoa(100 + m)[1:]
				}
			}
			if here && !used[i] { // the list itself, the first time
				used[i] = true
				f.Lists[i] = x
				continue
			}
			if k := slices.IndexFunc(f.Lists, func(o List) bool {
				return o.Kind == "event" && slices.Equal(o.Tracks, x.Tracks) && o.Name == x.Name && o.Hourly == x.Hourly && o.Minute == x.Minute && o.On == x.On && o.Cuts == x.Cuts
			}); k >= 0 {
				f.Lists[k].Slots = append(f.Lists[k].Slots, x.Slots...)
				continue
			}
			f.Lists = append(f.Lists, x)
		}
		if len(f.Lists) > MaxLists {
			return i18n.Err("too_many_playlists_in_it")
		}
	}
	list := func(l []string) string {
		slices.Sort(l)
		l = slices.Compact(l)
		if n := len(l); n > 12 {
			return strings.Join(l[:12], ", ") + " … +" + strconv.Itoa(n-12)
		}
		return strings.Join(l, ", ")
	}
	if len(absent) > 0 {
		f.note(i18n.Note("playlists_of_the_events_not_sent", "names", list(absent)))
	}
	if len(commands) > 0 {
		f.note(i18n.Note("events_that_are_commands", "names", list(commands)))
	}
	if len(yearly) > 0 {
		f.note(i18n.Note("events_of_every_year", "names", list(yearly)))
	}
	if past > 0 {
		f.note(i18n.Note("events_of_past_days", "n", past))
	}
	return nil
}

// when reads the time of an event. minutes: in every hour of the slots, at these. left says why it is not brought.
func when(e row, now string) (slots []Slot, minutes []int, left string) {
	day, clock, _ := strings.Cut(e["datetime"], " ")
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		day = ""
	}
	s := Slot{}
	useDate, useDays := e["usedate"] == "1", e["usedaysofweek"] == "1"
	if useDays {
		for i, c := range e["days"][:min(len(e["days"]), 7)] { // the week begins on Sunday
			if c == '1' {
				s.Days = append(s.Days, (i+6)%7+1)
			}
		}
		if len(s.Days) == 0 {
			return nil, nil, ""
		}
		slices.Sort(s.Days)
		if len(s.Days) == 7 {
			s.Days = nil
		}
	} else if !useDate || day == "" {
		return nil, nil, ""
	}
	if useDate && e["everyyear"] == "1" {
		return nil, nil, "yearly"
	}
	if useDate && !useDays {
		if day < now {
			return nil, nil, "past"
		}
		s.Date = day
	}
	if e["timetype"] != "1" {
		t, err := time.Parse("15:04", clock[:min(len(clock), 5)])
		if err != nil {
			if t, err = time.Parse("3:04", strings.TrimSuffix(clock[:min(len(clock), 5)], ":")); err != nil {
				return nil, nil, ""
			}
		}
		s.Start = t.Hour()*100 + t.Minute()
		s.End = s.Start
		return []Slot{s}, nil, ""
	}
	for m := range strings.SplitSeq(e["minutes"], ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(m)); err == nil && n >= 0 && n < 60 && !slices.Contains(minutes, n) {
			minutes = append(minutes, n)
		}
	}
	if len(minutes) == 0 {
		minutes = []int{0}
	}
	slices.Sort(minutes)
	hours := e["hours"][:min(len(e["hours"]), 24)]
	for h := 0; h < len(hours); h++ {
		if hours[h] != '1' {
			continue
		}
		x := s
		x.Start = h * 100
		for h < len(hours) && hours[h] == '1' {
			h++
		}
		x.End = h % 24 * 100
		slots = append(slots, x)
	}
	if len(slots) == 1 && slots[0].Start == 0 && slots[0].End == 0 { // all day: no slot would do, if there were no days to say
		slots[0].End = 2359
	}
	return slots, minutes, ""
}
