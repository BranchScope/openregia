package core

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// One file to ask for help: what the server is, how it is set up, what it measured and what it wrote in its logs, without anything
// that says whose it is.
//
// A list of what has to be taken out would always miss something. This goes the other way around: a word stays only if it is one
// that OpenRegia uses itself, in its texts or among the words of the errors. A name, an address, a key or a title is not. And since
// a station can be called "Night Music", what the database knows as a name goes away first, whatever words it is made of.

//go:embed helpwords.txt
var helpWords string

const (
	hiddenHere = "[hidden]"
	helpLines  = 120 // of each log
	helpTail   = 512 << 10
)

type cleaner struct {
	words   map[string]bool
	names   []string // in lower case, the longest first
	phrases []phrase // our own texts that have something of somebody inside
}

type phrase struct {
	re    *regexp.Regexp
	first string   // how it begins, to look at few of them
	holes []string // what goes in it
}

var (
	holeIn     = regexp.MustCompile(`\{\w+\}`)
	someWord   = regexp.MustCompile(`[\p{L}\p{M}\p{N}_]+`)
	someQuoted = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"?|“[^”]*”?|«[^»]*»?|`[^`]*`?|(^|[\\s(=:])'[^']*'")
	someCode   = regexp.MustCompile(`(?:internal|cmd)/[a-z]+/[a-z0-9_]+\.go:\d+`)
	someLink   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"]+`)
	someMail   = regexp.MustCompile(`[^\s"<>()]+@[^\s"<>()]+`)
	somePath   = regexp.MustCompile(`(?:[A-Za-z]:\\|\.{0,2}/)[^":\n]*`)
	someIP     = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b|\[?\b[0-9A-Fa-f]{0,4}(?::[0-9A-Fa-f]{0,4}){2,7}\]?(?:%\w+)?(?::\d+)?`)
	someHost   = regexp.MustCompile(`[\p{L}\p{N}_-]+(?:\.[\p{L}\p{N}_-]+)+(?::\d+)?`)
	someClock  = regexp.MustCompile(`^\d{1,2}(:\d\d){1,2}$`)
	someNumber = regexp.MustCompile(`^v?\d+(\.\d+){0,3}(ns|us|µs|ms|s|m|h|k|kb|mb|gb|hz|khz|p|x|fps)?$`)
	someSpan   = regexp.MustCompile(`^(\d+h)?(\d+m)?\d+(\.\d+)?(ns|us|µs|ms|s)$`)
	twiceOver  = regexp.MustCompile(regexp.QuoteMeta(hiddenHere) + `(?:[\s,;·/_.-]*` + regexp.QuoteMeta(hiddenHere) + `)+`)
	slogLine   = regexp.MustCompile(`^time=(\S+) level=(\w+) msg=("(?:[^"\\]|\\.)*"|\S+)(.*)$`)
	slogPair   = regexp.MustCompile(` ([A-Za-z_.]+)=("(?:[^"\\]|\\.)*"|\S*)`)
	liqLine    = regexp.MustCompile(`^(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d) \[([A-Za-z0-9_.]+):(\d)\] ?(.*)$`)
)

// freeText are the pairs of a log line that explain something. Of all the others only numbers stay.
var freeText = map[string]bool{"err": true, "error": true, "why": true, "reason": true, "said": true, "result": true, "msg": true, "what": true, "kind": true, "way": true, "step": true, "state": true, "service": true,
	"version": true, "type": true, "quality": true, "protocol": true, "codec": true, "system": true, "stack": true, "command": true, "where": true, "job": true}

func newCleaner(names []string) *cleaner {
	c := &cleaner{words: map[string]bool{}}
	add := func(s string) {
		for _, w := range someWord.FindAllString(holeIn.ReplaceAllString(s, " "), -1) {
			if strings.ContainsAny(w, "0123456789") && s != helpWords { // the number of an example
				continue
			}
			c.words[strings.ToLower(w)] = true
		}
	}
	add(helpWords)
	i18n.Every(func(s string) {
		add(s)
		parts := holeIn.Split(s, -1)
		if len(parts) < 2 || len(strings.TrimSpace(strings.Join(parts, ""))) < 8 {
			return
		}
		for i := range parts {
			parts[i] = regexp.QuoteMeta(parts[i])
		}
		if re, err := regexp.Compile(strings.Join(parts, "(.*?)") + `(?:$|[\s.;:])`); err == nil {
			first, _, _ := strings.Cut(s, "{")
			c.phrases = append(c.phrases, phrase{re, first, holeIn.FindAllString(s, -1)})
		}
	})
	slices.SortFunc(c.phrases, func(a, b phrase) int { return cmp.Compare(len(b.re.String()), len(a.re.String())) }) // the most precise first
	seen := map[string]bool{}
	for _, n := range names {
		if n = strings.ToLower(strings.TrimSpace(n)); len([]rune(n)) > 1 && !seen[n] {
			seen[n] = true
			c.names = append(c.names, n)
		}
	}
	slices.SortFunc(c.names, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return c
}

// text cleans words written for people, and the errors of other programs.
func (c *cleaner) text(s string) string {
	s = i18n.Show("en", strings.ToValidUTF8(s, ""))
	var kept []string
	stay := func(x string) string { kept = append(kept, x); return fmt.Sprintf("\x00%d\x00", len(kept)-1) }
	hide := func(string) string { return stay(hiddenHere) }
	s = c.unnamed(s, hide(""))
	s = someCode.ReplaceAllStringFunc(s, stay)
	s = c.unsaid(s, hide)
	s = someLink.ReplaceAllStringFunc(s, hide)
	s = someMail.ReplaceAllStringFunc(s, hide)
	s = someQuoted.ReplaceAllStringFunc(s, func(q string) string {
		if in := strings.Trim(q, "\"'` =(:"); someWord.FindString(in) == in && in == strings.ToLower(in) && c.known(in) { // the name of a piece of the program
			return q
		}
		return q[:len(q)-len(strings.TrimLeft(q, " =(:\t"))] + hide("")
	})
	s = somePath.ReplaceAllStringFunc(s, func(p string) string {
		if strings.Trim(p, "/. ") == "" || p[0] == '/' && len(p) > 1 && p[1] == ' ' {
			return p
		}
		return hide("")
	})
	s = someIP.ReplaceAllStringFunc(s, func(x string) string {
		if someClock.MatchString(x) || !strings.ContainsAny(x, "0123456789abcdefABCDEF") {
			return x
		}
		return hide("")
	})
	s = someHost.ReplaceAllStringFunc(s, func(x string) string {
		if someNumber.MatchString(strings.ToLower(x)) || someSpan.MatchString(x) {
			return stay(x)
		}
		return hide("")
	})
	s = someWord.ReplaceAllStringFunc(s, func(w string) string {
		if c.known(w) {
			return w
		}
		return hiddenHere
	})
	for i := len(kept) - 1; i >= 0; i-- {
		s = strings.ReplaceAll(s, fmt.Sprintf("\x00%d\x00", i), kept[i])
	}
	return strings.TrimSpace(twiceOver.ReplaceAllString(strings.ReplaceAll(s, "\x00", ""), hiddenHere))
}

// known tells whether a word is one of ours, or a number too short to be somebody's.
func (c *cleaner) known(w string) bool {
	l := strings.ToLower(w)
	if c.words[l] || someSpan.MatchString(l) {
		return true
	}
	if someNumber.MatchString(l) {
		return len(strings.TrimRightFunc(l, unicode.IsLetter)) < 6
	}
	if parts := strings.FieldsFunc(l, func(r rune) bool { return r == '_' }); len(parts) > 1 {
		return !slices.ContainsFunc(parts, func(p string) bool { return !c.known(p) })
	}
	return false
}

// unnamed takes away what the database knows as the name of somebody or of something.
func (c *cleaner) unnamed(s, instead string) string {
	low := strings.ToLower(s)
	if len(low) != len(s) { // some letters change size, and the places would not match any more
		s = low
	}
	for _, n := range c.names {
		for from := 0; ; {
			i := strings.Index(low[from:], n)
			if i < 0 {
				break
			}
			i += from
			end := i + len(n)
			if letterAt(low, i-1) && letterAt(n, 0) || letterAt(low, end) && letterAt(n, len(n)-1) { // the middle of a longer word
				from = i + 1
				continue
			}
			s, low = s[:i]+instead+s[end:], low[:i]+instead+low[end:]
			from = i + len(instead)
		}
	}
	return s
}

// letterAt tells whether the byte at a place is of a letter or of a digit. Outside of English every byte of a letter is above 127.
func letterAt(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	return s[i] >= 0x80 || unicode.IsLetter(rune(s[i])) || unicode.IsDigit(rune(s[i]))
}

// unsaid finds our own texts, and takes away what was put in them: the title of a track can be made of words of ours too.
func (c *cleaner) unsaid(s string, hide func(string) string) string {
	for _, p := range c.phrases {
		if p.first != "" && !strings.Contains(s, p.first) {
			continue
		}
		m := p.re.FindStringSubmatchIndex(s)
		if m == nil {
			continue
		}
		var out strings.Builder
		at := 0
		for i := 2; i+1 < len(m); i += 2 {
			if m[i] < 0 {
				continue
			}
			x := s[m[i]:m[i+1]]
			out.WriteString(s[at:m[i]])
			switch {
			case x == "" || someNumber.MatchString(strings.ToLower(x)) || strings.Contains(x, "\x00"):
				out.WriteString(x)
			case slices.Contains([]string{"{error}", "{err}", "{reason}", "{duration}", "{why}"}, p.holes[i/2-1]): // the words of another program are looked at one by one
				out.WriteString(x)
			default:
				out.WriteString(hide(x))
			}
			at = m[i+1]
		}
		out.WriteString(s[at:])
		return out.String()
	}
	return s
}

// line cleans a line of a log. Empty: it is not one.
func (c *cleaner) line(l string) (at, level, text string) {
	if m := slogLine.FindStringSubmatch(l); m != nil {
		if t, err := time.Parse(time.RFC3339Nano, m[1]); err == nil {
			at = t.UTC().Format("2006-01-02 15:04:05")
		}
		level, text = m[2], unquoted(m[3]) // these words are in the program: they are always the same
		for _, p := range slogPair.FindAllStringSubmatch(m[4], -1) {
			v := unquoted(p[2])
			switch {
			case freeText[p[1]]:
				v = c.text(v)
			case p[1] == "station" && len(v) < 6 && someNumber.MatchString(v):
			case !(someNumber.MatchString(v) || someSpan.MatchString(v)) || len(v) > 9:
				if v != "" && v != "true" && v != "false" {
					v = hiddenHere
				}
			}
			text += " · " + p[1] + ": " + v
		}
		return
	}
	if m := liqLine.FindStringSubmatch(l); m != nil {
		where := m[2]
		if !c.known(strings.ReplaceAll(where, ".", "_")) {
			where = hiddenHere
		}
		return strings.ReplaceAll(m[1], "/", "-"), m[3], "[" + where + "] " + c.text(m[4])
	}
	return "", "", ""
}

func unquoted(s string) string {
	if strings.HasPrefix(s, `"`) {
		if x, err := strconv.Unquote(s); err == nil {
			return x
		}
		return strings.Trim(s, `"`)
	}
	return s
}

// log cleans the end of a log: what went wrong, and the last lines whatever they are. The same thing many times is one line.
func (c *cleaner) log(raw string, wrong func(level string) bool) []string {
	type entry struct {
		at, level, text string
		times           int
	}
	var bad, all []*entry
	byText := map[string]*entry{}
	for _, l := range strings.Split(raw, "\n") {
		at, level, text := c.line(strings.TrimRight(l, "\r"))
		if at == "" {
			continue
		}
		all = append(all, &entry{at, level, text, 1})
		if !wrong(level) {
			continue
		}
		if x := byText[text]; x != nil {
			x.at, x.times = at, x.times+1
			continue
		}
		x := &entry{at, level, text, 1}
		byText[text] = x
		bad = append(bad, x)
	}
	slices.SortStableFunc(bad, func(a, b *entry) int { return cmp.Compare(a.at, b.at) })
	show := func(l []*entry, most int) (out []string) {
		for _, x := range l[max(0, len(l)-most):] {
			s := x.at + " " + x.level + " " + Clip(x.text, 600)
			if x.times > 1 {
				s += fmt.Sprintf(" (%d times, this is the last)", x.times)
			}
			out = append(out, s)
		}
		return
	}
	out := append([]string{fmt.Sprintf("What went wrong (%d different lines):", len(bad))}, show(bad, helpLines)...)
	return append(append(out, "", "The last lines:"), show(all, helpLines/2)...)
}

// facts writes down settings: switches and numbers as they are, of a text only whether there is one. said: the texts that are one of a
// few words, chosen from a list.
func facts(v any, said ...string) []string {
	b, _ := json.Marshal(v)
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var m map[string]any
	_ = d.Decode(&m)
	var out []string
	var walk func(before string, m map[string]any)
	walk = func(before string, m map[string]any) {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			name := before + k
			switch x := m[k].(type) {
			case bool:
				out = append(out, fmt.Sprintf("%s: %v", name, x))
			case json.Number:
				out = append(out, name+": "+x.String())
			case string:
				switch {
				case x == "":
					out = append(out, name+": (empty)")
				case slices.Contains(said, k) && len(x) < 20 && someWord.FindString(x) == x:
					out = append(out, name+": "+x)
				default:
					out = append(out, name+": (set)")
				}
			case []any:
				out = append(out, fmt.Sprintf("%s: %d in the list", name, len(x)))
			case map[string]any:
				walk(name+".", x)
			}
		}
	}
	walk("", m)
	return out
}

// knownNames are all those in the database: of people, of stations, and of what they made.
func (a *App) knownNames(ctx context.Context) []string {
	var out []string
	db := a.DB.WithContext(ctx)
	ask := func(table, col string, words bool) {
		if !db.Migrator().HasColumn(table, col) {
			return
		}
		var l []string
		// A list (emails, blocked numbers) comes as text too: its pieces are taken apart below.
		db.Raw("SELECT DISTINCT " + quoteName(col) + "::text FROM " + quoteName(table) + " WHERE " + quoteName(col) + " IS NOT NULL LIMIT 20000").Scan(&l)
		for _, s := range l {
			if strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") {
				out = append(out, strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(`[]{}",`, r) })...)
				continue
			}
			if s = i18n.Show("en", s); s == "openregia" || s == "OpenRegia" {
				continue
			}
			out = append(out, s)
			if words { // somebody is called by their surname too
				for _, w := range strings.Fields(s) {
					if len([]rune(w)) > 2 {
						out = append(out, w)
					}
				}
			}
		}
	}
	for _, p := range people {
		if p.Table == "audit_logs" || p.Table == "listeners" { // names of tracks and of pages: all the words of the world
			continue
		}
		for _, col := range p.Find {
			ask(p.Table, col, p.Table == "users" || p.Table == "streamers" || p.Table == "supporters")
		}
	}
	for table, cols := range map[string][]string{"stations": {"name", "short_name"}, "playlists": {"name"}, "shows": {"name"}, "podcasts": {"title"}, "events": {"title", "place"}, "storage_locations": {"name", "s3_bucket", "s3_endpoint", "sftp_host", "sftp_user"},
		"roles": {"name"}, "webhooks": {"name"}, "automations": {"name"}, "announcements": {"name"}, "jingles": {"name"}, "live_videos": {"name"}, "mounts": {"name", "display_name"}, "computers": {"name"}, "eyes": {"name"}, "languages": {"name"}, "relays": {"display_name", "mount"},
		"deck_keys": {"name"}, "smart_homes": {"address", "user", "topic"}, "live_sessions": {"host"}, "goals": {"title"}, "quizzes": {"question"}, "rundowns": {"name"}, "clocks": {"name"}, "music_sources": {"name"}} {
		for _, col := range cols {
			ask(table, col, false)
		}
	}
	s := a.Settings()
	return append(out, s.InstanceName, s.HTTPSDomain, s.SpareDomain, s.SMTPHost, s.SMTPUser, s.SMTPFrom, s.SMTPFromName, a.Cfg.Domain)
}

// HelpFile writes it all down, in English: it is for who helps.
func (a *App) HelpFile(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	c := newCleaner(slices.DeleteFunc(a.knownNames(ctx), func(s string) bool { return s == "" || s == "OpenRegia" }))
	db := a.DB.WithContext(ctx)
	var b strings.Builder
	put := func(title string, lines ...string) {
		fmt.Fprintf(&b, "\n== %s ==\n", title)
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	fmt.Fprintf(&b, "OpenRegia, a file to ask for help. Made on %s UTC.\nNames, addresses, keys, emails, IP addresses and titles are not in here: where there was one, it says %s.\nRead it before you send it: if something should not be here, delete it.\n", time.Now().UTC().Format("2006-01-02 15:04"), hiddenHere)

	first := func(name string, args ...string) string {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "nice", append([]string{"-n", "19", name}, args...)...).Output()
		if err != nil {
			return "not there"
		}
		l, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		return Clip(l, 120)
	}
	var pg string
	db.Raw("SHOW server_version").Row().Scan(&pg)
	ver := []string{"OpenRegia: " + Version, "Go: " + runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH, "PostgreSQL: " + cmp.Or(pg, "it does not answer"), "Liquidsoap: " + first("liquidsoap", "--version"), "FFmpeg: " + strings.TrimSpace(strings.Split(first("ffmpeg", "-version"), "Copyright")[0])}
	if h, err := host.InfoWithContext(ctx); err == nil {
		ver = append(ver, fmt.Sprintf("System: %s %s, Linux %s", h.Platform, h.PlatformVersion, h.KernelVersion), "On since: "+(time.Duration(h.Uptime)*time.Second).String())
	}
	put("Versions", append(ver, "OpenRegia on for: "+time.Since(a.Started).Round(time.Second).String())...)

	srv := []string{fmt.Sprintf("Processors: %d", runtime.NumCPU())}
	if l, err := cpu.InfoWithContext(ctx); err == nil && len(l) > 0 && l[0].ModelName != "" {
		srv = append(srv, "Model: "+l[0].ModelName)
	}
	if m, err := mem.VirtualMemory(); err == nil {
		srv = append(srv, fmt.Sprintf("Memory: %d MB, free %d MB", m.Total>>20, m.Available>>20))
	}
	if d, err := disk.Usage(a.Cfg.DataDir); err == nil {
		srv = append(srv, fmt.Sprintf("Disk: %s GB, free %s GB %s", gb(d.Total), gb(d.Free), d.Fstype))
	}
	if l, err := load.Avg(); err == nil {
		srv = append(srv, fmt.Sprintf("Load: %.2f %.2f %.2f", l.Load1, l.Load5, l.Load15))
	}
	if a.Cfg.Small {
		srv = append(srv, "Set up as a small server")
	}
	w := a.Work()
	put("Server", append(srv, fmt.Sprintf("Percent of a core now: radio %.0f, sound %.0f, video %.0f, jobs %.0f, program %.0f, other %.0f", w.Radio, w.Sound, w.Video, w.Jobs, w.Program, w.Other))...)

	var vs []model.Vital
	db.Where("moment > ?", time.Now().Add(-48*time.Hour)).Order("moment").Find(&vs)
	rows := []string{"hour (UTC) · processor % average and most · taken by the provider % · memory % · holes in the sound · seconds of silence · listeners dropped"}
	for i := 0; i < len(vs); {
		h, v, n := vs[i].Moment.UTC().Truncate(time.Hour), model.Vital{}, 0.0
		for ; i < len(vs) && vs[i].Moment.UTC().Truncate(time.Hour).Equal(h); i++ {
			x := vs[i]
			n++
			v.CPU, v.Stolen, v.Memory, v.Holes, v.Silent, v.Dropped = v.CPU+x.CPU, v.Stolen+x.Stolen, max(v.Memory, x.Memory), v.Holes+x.Holes, v.Silent+x.Silent, v.Dropped+x.Dropped
			v.CPUMax = max(v.CPUMax, x.CPUMax)
		}
		rows = append(rows, fmt.Sprintf("%s · %.0f %.0f · %.1f · %.0f · %d · %.1f · %d", h.Format("2006-01-02 15"), v.CPU/n, v.CPUMax, v.Stolen/n, v.Memory, v.Holes, v.Silent, v.Dropped))
	}
	put("Measures of the last two days", rows...)

	var notes []string
	warnings := a.Warnings()
	if t := a.TrialTrouble(); t != nil {
		warnings = append(warnings, *t)
	}
	for _, x := range warnings {
		notes = append(notes, x.ID+": "+c.text(x.Text))
	}
	if t := a.Trials(); len(t) > 0 {
		notes = append(notes, fmt.Sprintf("Last test of the backups: %s, %s", t[0].At.UTC().Format("2006-01-02"), cmp.Or(c.text(t[0].Failed()), "passed")))
	}
	if d := a.Drills(); len(d) > 0 {
		for _, p := range d[0].Parts {
			notes = append(notes, fmt.Sprintf("Last fire drill, %s: %.0f s broken, %.1f s of silence, back in %.1f s", p.Kind, p.Seconds, p.Quiet, p.Back))
		}
	}
	if len(notes) == 0 {
		notes = []string{"none"}
	}
	put("Warnings", notes...)

	put("Settings of the server", facts(a.Settings(), "locale", "analytics_level", "auto_update")...)

	var stores []model.StorageLocation
	db.Order("id").Find(&stores)
	rows = rows[:0]
	for i, l := range stores {
		rows = append(rows, fmt.Sprintf("%d: %s, %s, %s GB used, quota %s GB, second copy: %v", i+1, l.Type, cmp.Or(l.Adapter, "local"), gb(uint64(max(l.UsedBytes, 0))), gb(uint64(max(l.QuotaBytes, 0))), l.MirrorID > 0))
	}
	put("Storage", rows...)

	var tables []struct {
		Name  string
		Rows  int64
		Bytes int64
	}
	db.Raw(`SELECT relname AS name, greatest(reltuples, 0)::bigint AS rows, pg_total_relation_size(oid) AS bytes FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace ORDER BY 3 DESC LIMIT 25`).Scan(&tables)
	rows = rows[:0]
	for _, t := range tables {
		rows = append(rows, fmt.Sprintf("%s: about %d rows, %d MB", t.Name, t.Rows, t.Bytes>>20))
	}
	put("The largest tables", rows...)

	put("Log of OpenRegia", c.log(Tail(a.Path("openregia.log.1"), helpTail)+"\n"+Tail(a.Path("openregia.log"), helpTail), func(l string) bool { return l == "WARN" || l == "ERROR" })...)
	for i, e := range a.Engines() {
		a.helpStation(ctx, c, i+1, e, put)
	}
	return b.String()
}

func (a *App) helpStation(ctx context.Context, c *cleaner, n int, e *Engine, put func(string, ...string)) {
	st, ps, db := e.Station(), e.Status(), a.DB.WithContext(ctx)
	people, _ := a.Hub.Count(e.id)
	rows := []string{fmt.Sprintf("In the logs it is station %d. On air: %v, asleep: %v, wanted: %v, restarts: %d, live: %v, listeners: %d", e.id, ps.Running, ps.Asleep, ps.Wanted, ps.Restarts, e.Live() != nil, people.Total)}
	if ps.StartedAt != nil {
		rows = append(rows, "The engine is on for: "+time.Since(*ps.StartedAt).Round(time.Second).String())
	}
	if ps.LastError != "" {
		rows = append(rows, "Last error: "+c.text(ps.LastError))
	}
	for _, m := range e.Mounts() {
		rows = append(rows, fmt.Sprintf("Quality: %s %d kbit/s, main: %v", m.Format, m.Bitrate, m.IsDefault))
	}
	var lives []model.LiveVideo
	db.Where("station_id = ?", e.id).Order("id").Find(&lives)
	for _, l := range lives {
		rows = append(rows, fmt.Sprintf("Live video: %s %s, on: %v", c.text(l.Platform), c.text(l.Quality), l.IsEnabled))
	}
	if s := e.HomeState(); s.Since != nil || s.Error != "" {
		rows = append(rows, fmt.Sprintf("Smart home: connected: %v %s", s.Since != nil, c.text(s.Error)))
	}
	for _, x := range e.Health() {
		rows = append(rows, "Check: "+x.Level+", "+c.text(x.Title))
	}
	rows = append(rows, facts(struct {
		On  bool                  `json:"enabled"`
		HLS bool                  `json:"hls"`
		Bro model.BroadcastConfig `json:"broadcast"`
		Vid model.VideoConfig     `json:"video"`
	}{st.IsEnabled, st.EnableHLS, st.Broadcast, st.Video}, "crossfade_type", "processing", "hls_sound", "clean_recordings", "after_live", "cue_points", "page_quality", "show_quality")...)
	put(fmt.Sprintf("Station %d", n), rows...)
	put(fmt.Sprintf("Audio engine of station %d", n), c.log(Tail(e.LogPath()+".1", helpTail/4)+"\n"+Tail(e.LogPath(), helpTail/2), func(l string) bool { return l == "1" || l == "2" })...)
}
