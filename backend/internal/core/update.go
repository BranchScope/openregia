package core

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/carry"
	"openregia/internal/i18n"
)

// Updates. Once a day GitHub is asked which versions are out. Installing one is the job of a helper of its own
// (./openregia.sh updates on): it is the only one that can touch Docker, and from here it accepts a version number and
// nothing else, left in a folder that the two share.

// filesURL is where what comes with a version can be read.
const filesURL = "https://raw.githubusercontent.com/BranchScope/openregia/v%s/docker-compose.yml"

const releasesURL = "https://api.github.com/repos/BranchScope/openregia/releases?per_page=30"

type News struct {
	Version string    `json:"version"`
	Title   string    `json:"title"`
	Date    time.Time `json:"date"`
	Notes   string    `json:"notes"` // Markdown, in English
	URL     string    `json:"url"`
}

type Updates struct {
	Version   string     `json:"version"`
	Latest    string     `json:"latest"` // empty: nothing newer than this one
	News      []News     `json:"news"`   // newer than this one, the last first
	CheckedAt *time.Time `json:"checked_at"`
	Error     string     `json:"error"`
	Way       string     `json:"way"` // button, command, source
	State     string     `json:"state"`
	Target    string     `json:"target"`
	Bots      string     `json:"bots"`  // the same as state, for the last time the container of the bots was turned on or off
	HTTP3     string     `json:"http3"` // and of that of HTTP/3
	Log       string     `json:"log"`
	Night     *Night     `json:"night"`
	Cuts      bool       `json:"cuts"` // it replaces the carrier too: whoever is connected is disconnected, this once
	Live      []string   `json:"live"` // the stations where somebody would lose something: a live show, a live video, a call
}

type updates struct {
	mu   sync.Mutex
	news []News
	at   time.Time
	err  error
	why  string // it was not updated by itself: see night.go
	cuts string // the version that brings another carrier
}

var numbered = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// Newer compares two versions such as 1.10.0 and 1.9.2.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range 3 {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// checkUpdates runs every hour and asks once a day: more often would be of no use to anyone.
func (a *App) checkUpdates() {
	a.upd.mu.Lock()
	old := time.Since(a.upd.at) > 23*time.Hour || a.upd.err != nil
	a.upd.mu.Unlock()
	if s := a.Settings(); old && (s.UpdateCheck || s.AutoUpdate != "") {
		_ = a.CheckUpdates()
	}
}

// CheckUpdates asks GitHub now. It says nothing about this installation, not even its version.
func (a *App) CheckUpdates() error {
	news, err := a.releases()
	a.upd.mu.Lock()
	if a.upd.at, a.upd.err = time.Now(), err; err == nil {
		a.upd.news = news
	}
	a.upd.mu.Unlock()
	if v := a.UpdateReady(); err == nil && v != "" {
		cuts := ""
		if n := a.carrierOf(v); n > 0 && n != carry.Protocol {
			cuts = v
		}
		a.upd.mu.Lock()
		a.upd.cuts = cuts
		a.upd.mu.Unlock()
	}
	return err
}

var carrierName = regexp.MustCompile(`(?m)^\s*image:.*:carrier-(\d+)\s*$`)

// carrierOf is the number of the carrier that comes with a version. 0: it is not known.
func (a *App) carrierOf(v string) int {
	r, err := http.NewRequestWithContext(a.ctx, http.MethodGet, fmt.Sprintf(cmp.Or(os.Getenv("FILES_URL"), filesURL), v), nil)
	if err != nil {
		return 0
	}
	r.Header.Set("User-Agent", "OpenRegia")
	res, err := a.HTTP.Do(r)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	m := carrierName.FindSubmatch(b)
	if m == nil || res.StatusCode != http.StatusOK {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// LiveNow are the stations with somebody who would notice that the connections are closed: a live show, a live video or a call.
func (a *App) LiveNow() []string {
	l := []string{}
	for _, e := range a.running() {
		if e.Live() != nil || e.sendsVideo() || e.talks() {
			l = append(l, e.Current().Name)
		}
	}
	return l
}

func (a *App) releases() ([]News, error) {
	r, err := http.NewRequestWithContext(a.ctx, http.MethodGet, cmp.Or(os.Getenv("RELEASES_URL"), releasesURL), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "OpenRegia")
	res, err := a.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, i18n.Err("github_answered_code_try_later", "code", res.StatusCode)
	}
	var l []struct {
		Tag        string    `json:"tag_name"`
		Name       string    `json:"name"`
		Body       string    `json:"body"`
		URL        string    `json:"html_url"`
		Date       time.Time `json:"published_at"`
		Draft      bool      `json:"draft"`
		Prerelease bool      `json:"prerelease"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 4<<20)).Decode(&l); err != nil {
		return nil, err
	}
	out := []News{}
	for _, x := range l {
		v := strings.TrimPrefix(x.Tag, "v")
		if !x.Draft && !x.Prerelease && numbered.MatchString(v) && strings.HasPrefix(x.URL, "https://github.com/") {
			out = append(out, News{Version: v, Title: x.Name, Date: x.Date, Notes: x.Body, URL: x.URL})
		}
	}
	return out, nil
}

// UpdateReady is the last version, if it is newer than this one.
func (a *App) UpdateReady() (v string) {
	a.upd.mu.Lock()
	defer a.upd.mu.Unlock()
	if !numbered.MatchString(Version) { // the version in progress
		return ""
	}
	for _, n := range a.upd.news {
		if Newer(n.Version, Version) && (v == "" || Newer(n.Version, v)) {
			v = n.Version
		}
	}
	return
}

func updatesDir() string { return cmp.Or(os.Getenv("UPDATES_DIR"), "/updates") }

func fresh(name string, within time.Duration) bool {
	fi, err := os.Stat(filepath.Join(updatesDir(), name))
	return err == nil && time.Since(fi.ModTime()) < within
}

// Updates says what is new and how an update is going.
func (a *App) Updates() Updates {
	u := Updates{Version: Version, Latest: a.UpdateReady(), News: []News{}, Way: "command", Live: a.LiveNow()}
	a.upd.mu.Lock()
	u.Cuts = u.Latest != "" && a.upd.cuts == u.Latest
	for _, n := range a.upd.news {
		if u.Latest != "" && Newer(n.Version, Version) {
			u.News = append(u.News, n)
		}
	}
	if !a.upd.at.IsZero() {
		u.CheckedAt = Ptr(a.upd.at)
	}
	if a.upd.err != nil {
		u.Error = Explain(a.upd.err)
	}
	a.upd.mu.Unlock()
	if fresh("alive", 30*time.Second) {
		u.Way = "button"
	}
	var s struct{ State, Version string }
	if b, err := os.ReadFile(filepath.Join(updatesDir(), "state")); err == nil && json.Unmarshal(b, &s) == nil {
		u.State, u.Target = s.State, s.Version
		if u.State == "running" && !fresh("log", 30*time.Minute) {
			u.State = "failed" // it was cut short: the computer went off, perhaps
		}
		if u.State != "done" {
			u.Log = Tail(filepath.Join(updatesDir(), "log"), 20_000)
		}
	}
	if fresh("request", time.Minute) {
		b, _ := os.ReadFile(filepath.Join(updatesDir(), "request"))
		u.State, u.Target, u.Log = "running", strings.TrimPrefix(string(b), "auto "), ""
	}
	if what, _, ok := strings.Cut(u.Target, " "); ok && (what == "bots" || what == "http3") {
		x := &u.Bots
		if what == "http3" {
			x = &u.HTTP3
		}
		*x, u.State, u.Target, u.Log = u.State, "", "", ""
		if *x == "done" && !fresh("state", 2*time.Minute) {
			*x = ""
		}
	} else if !numbered.MatchString(u.Target) {
		u.Target = ""
	}
	return u
}

// Update asks the helper to move to a version that is known to be out.
func (a *App) Update(version string) error {
	u := a.Updates()
	if u.Way != "button" {
		return i18n.Err("updates_from_here_are_off")
	}
	if u.State == "running" || u.Bots == "running" || u.HTTP3 == "running" {
		return i18n.Err("an_update_is_already_running")
	}
	for _, n := range u.News {
		if n.Version == version {
			return askHelper(version)
		}
	}
	return i18n.Err("this_version_is_not_newer")
}

// TurnBots asks the helper to start the container of the voice and of the calls, or to stop it.
func (a *App) TurnBots(on bool) error {
	switch u := a.Updates(); {
	case u.Way != "button":
		return i18n.Err("updates_from_here_are_off")
	case u.State == "running" || u.Bots == "running" || u.HTTP3 == "running":
		return i18n.Err("an_update_is_already_running")
	case on:
		return askHelper("bots on")
	}
	return askHelper("bots off")
}

func askHelper(what string) error {
	p := filepath.Join(updatesDir(), "request")
	if err := os.WriteFile(p+".new", []byte(what), 0o644); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}
