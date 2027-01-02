package core

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The news: the headlines of the sites the station chose, read by a synthetic voice.

const (
	MaxFeeds     = 6
	MaxHeadlines = 10
)

// Headline is an entry of a site.
type Headline struct {
	Title string
	More  string
	At    time.Time
}

type headlines struct {
	mu   sync.Mutex
	seen map[string]feed
}

type feed struct {
	list []Headline
	at   time.Time
	err  error
}

var (
	htmlTag = regexp.MustCompile(`(?s)<!--.*?-->|<(script|style)\b.*?</(script|style)>|<[^>]*>`)
	webLink = regexp.MustCompile(`https?://\S+`)
)

// readable takes out of a text what a voice cannot say.
func readable(s string, n int) string {
	s = html.UnescapeString(htmlTag.ReplaceAllString(html.UnescapeString(s), " "))
	s = strings.Join(strings.Fields(webLink.ReplaceAllString(OneLine(s), "")), " ")
	if r := []rune(s); len(r) > n { // up to the last whole sentence, or the last whole word
		s = string(r[:n])
		if i := strings.LastIndexAny(s, ".!?。！？"); i > n/3 {
			return strings.TrimSpace(s[:i+1])
		}
		if i := strings.LastIndexByte(s, ' '); i > 0 {
			s = s[:i]
		}
	}
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?…") && !strings.HasSuffix(s, "。") {
		s = strings.TrimRight(s, ",;:-– ") + "."
	}
	return s
}

// readFeed understands RSS, RDF and Atom.
func readFeed(r io.Reader) ([]Headline, error) {
	type entry struct {
		Title       string `xml:"title"`
		Description string `xml:"description"`
		Summary     string `xml:"summary"`
		Date        string `xml:"pubDate"`
		DC          string `xml:"http://purl.org/dc/elements/1.1/ date"`
		Published   string `xml:"published"`
		Updated     string `xml:"updated"`
	}
	var f struct {
		XMLName xml.Name
		Items   []entry `xml:"channel>item"`
		RDF     []entry `xml:"item"`
		Atom    []entry `xml:"entry"`
	}
	d := xml.NewDecoder(r)
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset
	if err := d.Decode(&f); err != nil {
		return nil, err
	}
	out := []Headline{}
	for _, x := range slices.Concat(f.Items, f.RDF, f.Atom) {
		h := Headline{Title: readable(x.Title, 220), More: readable(cmp.Or(x.Description, x.Summary), 320)}
		if h.Title == "" {
			continue
		}
		for _, layout := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", time.RFC3339, "2006-01-02T15:04:05Z0700"} {
			if t, err := time.Parse(layout, strings.TrimSpace(cmp.Or(x.Date, x.Published, x.Updated, x.DC))); err == nil {
				h.At = t
				break
			}
		}
		if out = append(out, h); len(out) == 100 {
			break
		}
	}
	return out, nil
}

// charset reads the older sites, in the alphabet of western Europe.
func charset(name string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(name) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return in, nil
	case "iso-8859-1", "iso-8859-15", "latin1", "windows-1252":
		b, err := io.ReadAll(in)
		if err != nil {
			return nil, err
		}
		var s strings.Builder
		for _, c := range b {
			if r, ok := windows1252[c]; ok {
				s.WriteRune(r)
			} else {
				s.WriteRune(rune(c))
			}
		}
		return strings.NewReader(s.String()), nil
	}
	return nil, fmt.Errorf("unknown alphabet %s", name)
}

var windows1252 = map[byte]rune{0x80: '€', 0x85: '…', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x96: '–', 0x97: '—'}

// feedOf reads a site, at most every ten minutes. When it does not answer, what it said before is still good.
func (a *App) feedOf(ctx context.Context, address string) ([]Headline, error) {
	a.headlines.mu.Lock()
	old, ok := a.headlines.seen[address]
	a.headlines.mu.Unlock()
	if ok && time.Since(old.at) < 10*time.Minute {
		return old.list, old.err
	}
	now := feed{at: time.Now()}
	now.list, now.err = func() ([]Headline, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, i18n.Err("invalid_address")
		}
		req.Header.Set("User-Agent", "OpenRegia/"+Version+" (+https://github.com/BranchScope/openregia)")
		req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8")
		r, err := a.far.Do(req)
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			return nil, errors.New(r.Status)
		}
		l, err := readFeed(io.LimitReader(r.Body, 4<<20))
		if err != nil || len(l) == 0 {
			return nil, i18n.Err("there_are_no_headlines_at_this_address")
		}
		return l, nil
	}()
	if now.err != nil && len(old.list) > 0 && time.Since(old.at) < 3*time.Hour {
		return old.list, nil
	}
	a.headlines.mu.Lock()
	if a.headlines.seen == nil || len(a.headlines.seen) > 200 {
		a.headlines.seen = map[string]feed{}
	}
	a.headlines.seen[address] = now
	a.headlines.mu.Unlock()
	return now.list, now.err
}

// CheckFeed tells whether an address has headlines, and which.
func (a *App) CheckFeed(ctx context.Context, address string) ([]string, error) {
	l, err := a.feedOf(ctx, address)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, h := range l[:min(len(l), 3)] {
		out = append(out, h.Title)
	}
	return out, nil
}

// News are the latest headlines of an announcement, taking turns between the sites. Those of more than a day ago are not news.
func (a *App) News(ctx context.Context, n *model.Announcement) []string {
	var all [][]Headline
	var wait sync.WaitGroup
	feeds := n.Feeds[:min(len(n.Feeds), MaxFeeds)]
	all = make([][]Headline, len(feeds))
	for i, f := range feeds {
		wait.Go(func() {
			l, err := a.feedOf(ctx, f)
			if err != nil {
				slog.Info("no headlines", "from", f, "error", err)
				return
			}
			l = slices.DeleteFunc(slices.Clone(l), func(h Headline) bool { return !h.At.IsZero() && time.Since(h.At) > 26*time.Hour })
			slices.SortStableFunc(l, func(a, b Headline) int { return b.At.Compare(a.At) })
			all[i] = l
		})
	}
	wait.Wait()
	want := max(1, min(n.NewsCount, MaxHeadlines))
	if n.NewsCount == 0 {
		want = 4
	}
	out, seen := []string{}, map[string]bool{}
	for turn, more := 0, true; more && len(out) < want; turn++ {
		more = false
		for _, l := range all {
			if turn >= len(l) || len(out) >= want {
				continue
			}
			more = true
			h := l[turn]
			if k := strings.ToLower(h.Title); seen[k] {
				continue
			} else {
				seen[k] = true
			}
			text := h.Title
			if n.NewsMore && h.More != "" && !strings.HasPrefix(strings.ToLower(h.More), strings.ToLower(strings.TrimRight(h.Title, "."))) {
				text += " " + h.More
			}
			out = append(out, text)
		}
	}
	return out
}

// bulletin puts the news together: a jingle, the voice with a breath between the headlines, music under it.
func (e *Engine) bulletin(ctx context.Context, n *model.Announcement, parts []string) (string, error) {
	if len(parts) == 0 {
		return "", i18n.Err("there_is_no_news_right_now")
	}
	files, wrong := make([]string, len(parts)), make([]error, len(parts))
	var wait sync.WaitGroup
	for i, p := range parts { // asked all together: the voice goes from one to the next without waiting
		wait.Go(func() { files[i], wrong[i] = e.speak(ctx, n.Voice, p, n.Speed) })
	}
	wait.Wait()
	if err := cmp.Or(wrong...); err != nil {
		return "", err
	}
	return e.dress(ctx, files, n.IntroID, n.BedID)
}

// dress puts the voices one after the other, with the jingle before and the music under them.
func (e *Engine) dress(ctx context.Context, files []string, introID, bedID *uint) (string, error) {
	intro, bed := e.under(introID), e.under(bedID)
	id := sha256.Sum256([]byte(fmt.Sprint("news 1|", strings.Join(files, "|"), "|", intro, "|", bed)))
	to := e.app.Path("cache", "speech", hex.EncodeToString(id[:12])+".wav")
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	args := []string{"-n", "5", "ffmpeg", "-y", "-v", "error"}
	graph, voices := "", ""
	length := 0.0
	for i, f := range files {
		args = append(args, audio.In(f)...)
		info, err := audio.Probe(f)
		if err != nil {
			return "", err
		}
		length += info.Duration + pause
		graph += fmt.Sprintf("[%d:a]aresample=48000,aformat=channel_layouts=mono,apad=pad_dur=%.2f[v%d];", i, pause, i)
		voices += fmt.Sprintf("[v%d]", i)
	}
	graph += fmt.Sprintf("%sconcat=n=%d:v=0:a=1,loudnorm=I=-16:TP=-1.5:LRA=11,aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo[voice];", voices, len(files))
	last := "[voice]"
	at := len(files)
	if bed.file != "" {
		args = append(append(args, "-stream_loop", "-1"), audio.In(bed.file)...)
		whole := length + 3.5 // the music starts before the voice, and leaves after it
		graph += fmt.Sprintf("[voice]adelay=1500:all=1[late];[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=0:%.2f,volume=%.2fdB,afade=t=in:d=0.5,afade=t=out:st=%.2f:d=2[bed];[bed][late]amix=inputs=2:duration=first:normalize=0[mixed];", at, whole, bed.gain-17, whole-2)
		last = "[mixed]"
		at++
	}
	if intro.file != "" {
		args = append(args, audio.In(intro.file)...)
		graph += fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=0:30,volume=%.2fdB[intro];[intro]%sconcat=n=2:v=0:a=1[all];", at, intro.gain, last)
		last = "[all]"
	}
	tmp := to + "." + Token(4) + ".wav"
	defer os.Remove(tmp)
	args = append(args, "-filter_complex", strings.TrimSuffix(graph, ";"), "-map", last, "-ar", "48000", "-ac", "2", "-c:a", "pcm_s16le", tmp)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	if out, err := exec.CommandContext(ctx, "nice", args...).CombinedOutput(); err != nil {
		return "", fmt.Errorf("%w: %s", err, short(string(out), 300))
	}
	return to, os.Rename(tmp, to)
}

const pause = 0.55 // seconds between two headlines

type under struct {
	file string
	gain float64 // to reach the volume of the voice
}

// under finds a track that plays with the news. Without it the news goes on air anyway.
func (e *Engine) under(id *uint) under {
	if id == nil {
		return under{}
	}
	var m model.Media
	if e.app.DB.Where("storage_id = ?", e.st.Load().MediaStorageID).First(&m, *id).Error != nil {
		return under{}
	}
	d, err := e.app.Driver(m.StorageID)
	if err != nil {
		return under{}
	}
	f, err := fetch(d, m.Path, 8*time.Second)
	if err != nil {
		return under{}
	}
	g := 0.0
	if m.Loudness != nil {
		g = max(-24, min(-16-*m.Loudness, 12))
	}
	return under{f, g}
}

// prepareNews reads the headlines aloud a few minutes before they are needed: on a small server the voice takes its time.
func (a *App) prepareNews() {
	if !a.BotsOn() {
		return
	}
	var l []model.Announcement
	a.DB.Where("is_enabled AND text LIKE ?", "%{news}%").Find(&l)
	for i := range l {
		n := &l[i]
		e := a.Engine(n.StationID)
		at := time.Now().In(e.Loc()).Add(5 * time.Minute)
		if _, ok := hoursAt(n.StartTime, n.EndTime, n.Days, "", "", at); !ok || !e.Running() || (at.Minute()-n.Minute+60)%60 >= 5 {
			continue
		}
		ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
		if _, _, err := e.Announce(ctx, n, at); err != nil {
			slog.Warn("news not ready", "station", n.StationID, "name", n.Name, "error", err)
		}
		cancel()
	}
}
