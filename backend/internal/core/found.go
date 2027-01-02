package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"

	"gorm.io/gorm"
)

// The directories of radio stations: what they ask, whether the open one has it right, and the file for the car radios.

// FoundCard is what the station answers to a directory.
type FoundCard struct {
	model.Found
	Name     string        `json:"name"`
	Slogan   string        `json:"slogan"`
	Short    string        `json:"short"` // the description of the station
	Page     string        `json:"page"`  // here. Empty: the page is closed
	Site     string        `json:"site"`  // the website of the station, or its page here
	Streams  []FoundStream `json:"streams"`
	Logo     int           `json:"logo"` // the side of the one there is, the shorter one. 0: none
	Socials  []string      `json:"socials"`
	Secure   bool          `json:"secure"` // the addresses work from outside
	CarFile  string        `json:"car_file"`
	WavesNow []WaveAddress `json:"waves_now"`
}

type FoundStream struct {
	URL     string `json:"url"`
	Format  string `json:"format"`
	Bitrate int    `json:"bitrate"`
	Type    string `json:"type"`
}

// WaveAddress is where the cars look for a station they hear on the air.
type WaveAddress struct {
	Name   string `json:"name"` // the one to have at radiodns.org
	Bearer string `json:"bearer"`
}

var streamTypes = map[string]string{"mp3": "audio/mpeg", "aac": "audio/aac", "aacplus": "audio/aacp"}

// foundStreams are the addresses a directory can take: one of the formats they all play, the best known first.
func (e *Engine) foundStreams() []FoundStream {
	st, out, first := e.st.Load(), []FoundStream{}, 0
	for _, m := range e.Mounts() {
		typ := streamTypes[m.Format]
		if typ == "" || !m.IsVisible || m.OnlySupporters {
			continue
		}
		s := FoundStream{cmp.Or(m.CustomURL, e.app.URL("/listen/"+st.ShortName+"/"+url.PathEscape(m.Name))), m.Format, m.Bitrate, typ}
		if m.IsDefault {
			out = slices.Insert(out, 0, s)
			first = 1
		} else {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out[first:], func(a, b FoundStream) int { return cmp.Compare(b2i(a.Format != "mp3"), b2i(b.Format != "mp3")) })
	return out
}

func (e *Engine) FoundCard() FoundCard {
	st, a := e.st.Load(), e.app
	c := FoundCard{Found: st.Found, Name: st.Name, Slogan: st.Branding.Tagline, Short: st.Description, Streams: e.foundStreams(), Socials: []string{}, WavesNow: []WaveAddress{}}
	if st.EnablePublicPage {
		c.Page = a.URL("/" + st.ShortName)
	}
	c.Site = cmp.Or(st.URL, c.Page)
	if m := a.Logo(st); m != nil {
		c.Logo = min(m.Bounds().Dx(), m.Bounds().Dy())
	}
	for _, s := range []string{st.Branding.Instagram, st.Branding.Facebook} {
		if strings.HasPrefix(s, "http") {
			c.Socials = append(c.Socials, s)
		}
	}
	u, err := url.Parse(a.Settings().BaseURL)
	c.Secure = err == nil && u.Scheme == "https" && strings.Contains(u.Hostname(), ".") && a.CheckAddress(u.String()) == nil
	c.CarFile = a.URL(CarPath)
	for _, w := range st.Found.Waves {
		c.WavesNow = append(c.WavesNow, waveAddress(w))
	}
	if c.Sent == nil {
		c.Sent = map[string]string{}
	}
	if len(c.Genres) == 0 && st.Genre != "" {
		c.Genres = []string{st.Genre}
	}
	for _, l := range []*[]string{&c.Genres, &c.Languages} {
		if *l == nil {
			*l = []string{}
		}
	}
	if c.Waves == nil {
		c.Waves = []model.Wave{}
	}
	return c
}

var (
	twoLetters = regexp.MustCompile(`^[A-Z]{2}$`)
	aLanguage  = regexp.MustCompile(`^[a-z]{2,3}$`)
	twoHex     = regexp.MustCompile(`^[0-9a-f]{2}$`)
	fourHex    = regexp.MustCompile(`^[0-9a-f]{4}$`)
	serviceHex = regexp.MustCompile(`^([0-9a-f]{4}|[0-9a-f]{8})$`)
	partHex    = regexp.MustCompile(`^[0-9a-f]([0-9a-f]{2})?$`)
	aDirectory = regexp.MustCompile(`^[a-z_]{2,30}$`)
)

// SaveFound keeps the answers, once they are in order.
func (e *Engine) SaveFound(db *gorm.DB, in model.Found) error {
	line := func(s string, n int) string { return Clip(strings.TrimSpace(OneLine(s)), n) }
	in.City, in.Country, in.About = line(in.City, 80), strings.ToUpper(strings.TrimSpace(in.Country)), Clip(strings.TrimSpace(Clean(in.About)), 1000)
	if in.Country != "" && !twoLetters.MatchString(in.Country) {
		return i18n.Err("choose_the_country")
	}
	genres := []string{}
	for _, g := range in.Genres {
		if g = line(g, 40); g != "" && len(genres) < 5 && !slices.ContainsFunc(genres, func(x string) bool { return strings.EqualFold(x, g) }) {
			genres = append(genres, g)
		}
	}
	in.Genres, in.Languages = genres, slices.DeleteFunc(slices.Clone(in.Languages), func(l string) bool { return !aLanguage.MatchString(l) })
	if in.Languages = in.Languages[:min(5, len(in.Languages))]; in.Languages == nil {
		in.Languages = []string{}
	}
	sent := map[string]string{}
	for k, v := range in.Sent {
		if _, err := time.Parse(time.DateOnly, v); err == nil && aDirectory.MatchString(k) && len(sent) < 40 {
			sent[k] = v
		}
	}
	in.Sent = sent
	if len(in.Waves) > 20 {
		in.Waves = in.Waves[:20]
	}
	in.Waves = slices.Clone(in.Waves)
	for i := range in.Waves {
		w := &in.Waves[i]
		for _, s := range []*string{&w.ECC, &w.PI, &w.EID, &w.SID, &w.SC} {
			*s = strings.ToLower(strings.TrimSpace(*s))
		}
		if !twoHex.MatchString(w.ECC) {
			return i18n.Err("the_country_code_has_two_characters")
		}
		switch w.Kind {
		case "fm":
			if w.MHz = math.Round(w.MHz*100) / 100; w.MHz < 64 || w.MHz > 108 || !fourHex.MatchString(w.PI) {
				return i18n.Err("write_the_frequency_and_the_pi_code")
			}
			w.EID, w.SID, w.SC = "", "", ""
		case "dab":
			w.SC = cmp.Or(w.SC, "0")
			if !fourHex.MatchString(w.EID) || !serviceHex.MatchString(w.SID) || !partHex.MatchString(w.SC) {
				return i18n.Err("write_the_codes_of_the_dab")
			}
			w.MHz, w.PI = 0, ""
		default:
			return i18n.Err("write_the_frequency_and_the_pi_code")
		}
	}
	if err := db.Model(&model.Station{ID: e.id}).Select("Found").Updates(&model.Station{Found: in}).Error; err != nil {
		return err
	}
	e.Reload()
	return nil
}

// ---------------------------------------------------------------- the logo

// Logo is the largest picture of it that there is. The large one is of use only when it came together with the other: taking back an
// upload may have left behind the one of another logo.
func (a *App) Logo(st *model.Station) image.Image {
	if st.Branding.Logo == "" {
		return nil
	}
	small, large := a.BrandPath(st, "logo"), a.BrandPath(st, "logo_large")
	x, e1 := os.Stat(small)
	y, e2 := os.Stat(large)
	if e1 == nil && e2 == nil && y.ModTime().Sub(x.ModTime()).Abs() < time.Minute {
		if m := openImage(large); m != nil {
			return m
		}
	}
	return openImage(small)
}

// LogoSizes are the ones a directory or a car asks for.
var LogoSizes = []string{"32x32", "112x32", "128x128", "320x240", "512x512", "600x600", "1024x300", "1200x1200"}

// FoundLogo is the logo in a size, on a color that lets it be seen or on nothing. Each one is drawn once.
func (e *Engine) FoundLogo(size string, clear bool) ([]byte, error) {
	var w, h int
	if _, err := fmt.Sscanf(size, "%dx%d", &w, &h); err != nil || !slices.Contains(LogoSizes, size) {
		return nil, nil
	}
	st := e.st.Load()
	name := fmt.Sprintf("%d-%s-%t-", e.id, size, clear)
	to := e.app.Path("cache", "logos", name+HashToken(fmt.Sprint(st.Name, st.Branding.Accent, st.Branding.Logo))[:12]+".png")
	if b, err := os.ReadFile(to); err == nil {
		return b, nil
	}
	e.app.found.Lock()
	defer e.app.found.Unlock()
	var b bytes.Buffer
	if err := png.Encode(&b, video.Plate(st.Name, hexToColor(st.Branding.Accent), e.app.Logo(st), w, h, clear)); err != nil {
		return nil, err
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(to), name+"*"))
	for _, f := range old {
		_ = os.Remove(f)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err == nil {
		if err = os.WriteFile(to, b.Bytes(), 0o644); err != nil {
			slog.Warn("a logo could not be kept", "error", err)
		}
	}
	return b.Bytes(), nil
}

func (e *Engine) logoURL(size string) string {
	st := e.st.Load()
	return e.app.URL("/api/public/" + url.PathEscape(st.ShortName) + "/logo/" + size + ".png")
}

// FoundHeads is what the stream adds to its name for the directories that read it there, such as Radio Browser: with these they correct
// what they have by themselves. The names are those of stream-meta.info, version 2.
func (e *Engine) FoundHeads() [][2]string {
	st := e.st.Load()
	if !st.Found.Tell {
		return nil
	}
	out := [][2]string{{"icy-version", "2"}, {"icy-index-metadata", "1"}}
	if l := e.foundStreams(); len(l) > 0 {
		out = append(out, [2]string{"icy-main-stream-url", l[0].URL})
	}
	if st.Branding.Logo != "" {
		out = append(out, [2]string{"icy-logo", e.logoURL("600x600")})
	}
	if st.Found.Country != "" {
		out = append(out, [2]string{"icy-country-code", st.Found.Country})
	}
	if l := st.Found.Languages; len(l) > 0 {
		out = append(out, [2]string{"icy-language-codes", strings.Join(l, ",")})
	}
	return out
}

// ---------------------------------------------------------------- the open directory

// FoundEntry is a station as Radio Browser has it, and what is not right any more.
type FoundEntry struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	URL     string       `json:"url"`
	Home    string       `json:"home"`
	Logo    string       `json:"logo"`
	Country string       `json:"country"`
	Works   bool         `json:"works"`
	Checked *time.Time   `json:"checked"`
	Wrong   []FoundWrong `json:"wrong"`
}

// FoundWrong: what is address, http, off, name, logo, no_logo, page or no_page.
type FoundWrong struct {
	What string `json:"what"`
	Here string `json:"here,omitempty"`
}

type FoundAnswer struct {
	Ours   []FoundEntry `json:"ours"`
	Others []FoundEntry `json:"others"` // the same name, and nothing else of ours: another station, or an address of long ago
	More   bool         `json:"more"`
}

type browserStation struct {
	ID        string `json:"stationuuid"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Resolved  string `json:"url_resolved"`
	Home      string `json:"homepage"`
	Icon      string `json:"favicon"`
	Country   string `json:"countrycode"`
	Works     int    `json:"lastcheckok"`
	CheckedAt string `json:"lastchecktime_iso8601"`
}

const browserMost = 100

// AskDirectory looks for a name in Radio Browser, which is free and open to everybody. Nothing but the name leaves.
func (e *Engine) AskDirectory(ctx context.Context, name string) (*FoundAnswer, error) {
	if name = Clip(strings.TrimSpace(OneLine(name)), 80); name == "" {
		return nil, i18n.Err("write_a_name_to_look_for")
	}
	q := url.Values{"name": {name}, "limit": {fmt.Sprint(browserMost)}, "hidebroken": {"false"}, "order": {"votes"}, "reverse": {"true"}}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(cmp.Or(os.Getenv("RADIO_BROWSER_URL"), "https://all.api.radio-browser.info"), "/")+"/json/stations/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	res, err := e.app.outside(20 * time.Second).Do(req)
	if err != nil {
		slog.Warn("Radio Browser does not answer", "error", err)
		return nil, i18n.Err("the_directory_does_not_answer")
	}
	defer res.Body.Close()
	var l []browserStation
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&l) != nil {
		slog.Warn("Radio Browser answered something else", "status", res.StatusCode)
		return nil, i18n.Err("the_directory_does_not_answer")
	}
	us := e.foundUs()
	out := &FoundAnswer{Ours: []FoundEntry{}, Others: []FoundEntry{}, More: len(l) >= browserMost}
	for _, x := range l {
		ours, entry := us.judge(x)
		if ours {
			out.Ours = append(out.Ours, entry)
		} else if sameName(x.Name, us.name) && len(out.Others) < 20 {
			out.Others = append(out.Others, entry)
		}
	}
	return out, nil
}

// foundUs is how to recognize the station in the lists of somebody else.
type foundUs struct {
	name, short, page, site string
	host                    string
	streams                 []string
	hls                     bool
}

func (e *Engine) foundUs() foundUs {
	st := e.st.Load()
	u := foundUs{name: st.Name, short: st.ShortName, page: e.app.URL("/" + st.ShortName), site: st.URL, hls: st.EnableHLS}
	if b, err := url.Parse(e.app.Settings().BaseURL); err == nil {
		u.host = strings.ToLower(b.Hostname())
	}
	for _, m := range e.Mounts() {
		u.streams = append(u.streams, cmp.Or(m.CustomURL, e.app.URL("/listen/"+st.ShortName+"/"+url.PathEscape(m.Name))))
	}
	return u
}

// bareURL is an address without what does not change where it goes.
func bareURL(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + strings.TrimRight(u.Path, "/")
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// judge tells whether an entry is of this station, and what is wrong in it.
func (us foundUs) judge(x browserStation) (bool, FoundEntry) {
	out := FoundEntry{ID: x.ID, Name: x.Name, URL: x.URL, Home: x.Home, Logo: x.Icon, Country: x.Country, Works: x.Works == 1, Wrong: []FoundWrong{}}
	if t, err := time.Parse(time.RFC3339, x.CheckedAt); err == nil {
		out.Checked = &t
	}
	// Somebody else may have a station on this same server.
	here := func(s string) bool {
		u, err := url.Parse(strings.TrimSpace(s))
		if err != nil || u.Host == "" || us.host == "" || strings.ToLower(u.Hostname()) != us.host {
			return false
		}
		return slices.Contains(strings.Split(strings.ToLower(u.Path), "/"), strings.ToLower(us.short)) || sameName(x.Name, us.name)
	}
	good := slices.ContainsFunc(us.streams, func(s string) bool { return bareURL(s) == bareURL(x.URL) }) || us.hls && strings.HasPrefix(bareURL(x.URL), strings.TrimPrefix(us.host, "www.")+"/hls/"+us.short+"/")
	if !good && !here(x.URL) && !here(x.Resolved) && !here(x.Home) && (us.site == "" || bareURL(us.site) != bareURL(x.Home)) {
		return false, out
	}
	wrong := func(what, here string) { out.Wrong = append(out.Wrong, FoundWrong{what, here}) }
	switch {
	case !good && len(us.streams) > 0:
		wrong("address", us.streams[0])
	case strings.HasPrefix(strings.ToLower(x.URL), "http:") && slices.ContainsFunc(us.streams, func(s string) bool { return strings.HasPrefix(s, "https:") && bareURL(s) == bareURL(x.URL) }):
		wrong("http", us.streams[slices.IndexFunc(us.streams, func(s string) bool { return strings.HasPrefix(s, "https:") && bareURL(s) == bareURL(x.URL) })])
	case x.Works != 1:
		wrong("off", "")
	}
	if !sameName(x.Name, us.name) {
		wrong("name", us.name)
	}
	if x.Icon == "" {
		wrong("no_logo", "")
	} else if u, err := url.Parse(x.Icon); err != nil || strings.ToLower(u.Hostname()) != us.host {
		wrong("logo", "")
	} else if !strings.HasPrefix(u.Path, "/api/public/"+us.short+"/") { // the address of the station was another one
		wrong("old_logo", "")
	}
	if x.Home == "" {
		wrong("no_page", cmp.Or(us.site, us.page))
	} else if b := bareURL(x.Home); b != bareURL(us.site) && b != bareURL(us.page) {
		wrong("page", cmp.Or(us.site, us.page))
	}
	return true, out
}

// ---------------------------------------------------------------- the cars

// CarPath is where the radios of cars and other devices look for the names and the logos: ETSI TS 102 818 and RadioDNS, TS 103 270.
const CarPath = "/radiodns/spi/3.1/SI.xml"

// waveAddress works out where a car looks when it hears this.
func waveAddress(w model.Wave) WaveAddress {
	if w.Kind == "fm" {
		gcc, f := w.PI[:1]+w.ECC, fmt.Sprintf("%05.0f", w.MHz*100)
		return WaveAddress{f + "." + w.PI + "." + gcc + ".fm.radiodns.org", "fm:" + gcc + "." + w.PI + "." + f}
	}
	gcc := w.SID[:1] + w.ECC
	if len(w.SID) == 8 { // the long ones carry the country in them
		gcc = w.SID[2:3] + w.SID[:2]
	}
	return WaveAddress{w.SC + "." + w.SID + "." + w.EID + "." + gcc + ".dab.radiodns.org", "dab:" + gcc + "." + w.EID + "." + w.SID + "." + w.SC}
}

type (
	carFile struct {
		XMLName  xml.Name     `xml:"http://www.worlddab.org/schemas/spi serviceInformation"`
		Created  string       `xml:"creationTime,attr"`
		By       string       `xml:"originator,attr"`
		Lang     string       `xml:"xml:lang,attr"`
		Services []carService `xml:"services>service"`
	}
	carService struct {
		Short     string       `xml:"shortName"`
		Medium    string       `xml:"mediumName"`
		Long      string       `xml:"longName"`
		Media     []carMedia   `xml:"mediaDescription"`
		Languages []carLang    `xml:"presentationLanguage"`
		Keywords  string       `xml:"keywords,omitempty"`
		Links     []carLink    `xml:"link"`
		Bearers   []carBearer  `xml:"bearer"`
		Country   *carLocation `xml:"geolocation"`
	}
	carMedia struct {
		Text string   `xml:"shortDescription,omitempty"`
		Pic  *carLogo `xml:"multimedia"`
	}
	carLogo struct {
		URL    string `xml:"url,attr"`
		Type   string `xml:"type,attr"`
		Mime   string `xml:"mimeValue,attr,omitempty"`
		Height int    `xml:"height,attr,omitempty"`
		Width  int    `xml:"width,attr,omitempty"`
	}
	carLang struct {
		Code string `xml:"code,attr"`
	}
	carLink struct {
		URI  string `xml:"uri,attr"`
		Mime string `xml:"mimeValue,attr"`
	}
	carBearer struct {
		ID      string `xml:"id,attr"`
		Mime    string `xml:"mimeValue,attr,omitempty"`
		Bitrate int    `xml:"bitrate,attr,omitempty"`
		Cost    int    `xml:"cost,attr"`
	}
	carLocation struct {
		Country string `xml:"country"`
	}
)

// CarFile tells the names, the logos and the addresses of the stations that want to be in it. None: there is no file.
func (a *App) CarFile(now time.Time) ([]byte, error) {
	f := carFile{Created: now.UTC().Format(time.RFC3339), By: "OpenRegia", Lang: "en"}
	for _, st := range a.openStations() {
		if s := a.Engine(st.ID).carService(); len(s.Bearers) > 0 {
			f.Services = append(f.Services, s)
		}
	}
	if len(f.Services) == 0 {
		return nil, nil
	}
	b, err := xml.MarshalIndent(f, "", " ")
	return append([]byte(xml.Header), b...), err
}

// openStations are the ones with the file for the cars.
func (a *App) openStations() []*model.Station {
	var out []*model.Station
	a.emu.RLock()
	defer a.emu.RUnlock()
	for _, e := range a.engines {
		if st := e.Station(); st.IsEnabled && st.Found.Cars { // a copy of its own
			out = append(out, &st)
		}
	}
	slices.SortFunc(out, func(x, y *model.Station) int { return cmp.Compare(x.ID, y.ID) })
	return out
}

func (e *Engine) carService() carService {
	st := e.st.Load()
	name := strings.Join(strings.Fields(st.Name), " ")
	c := e.FoundCard()
	s := carService{Short: clipWord(name, 8), Medium: clipWord(name, 16), Long: Clip(name, 128), Keywords: strings.Join(c.Genres, ", ")}
	if d := strings.TrimSpace(st.Description); d != "" {
		s.Media = append(s.Media, carMedia{Text: Clip(OneLine(d), 180)})
	}
	for _, l := range [...]struct {
		size, typ string
		w, h      int
	}{{"32x32", "logo_colour_square", 0, 0}, {"112x32", "logo_colour_rectangle", 0, 0}, {"128x128", "logo_unrestricted", 128, 128}, {"320x240", "logo_unrestricted", 320, 240}, {"600x600", "logo_unrestricted", 600, 600}} {
		x := &carLogo{URL: e.logoURL(l.size), Type: l.typ, Width: l.w, Height: l.h}
		if l.w > 0 {
			x.Mime = "image/png"
		}
		s.Media = append(s.Media, carMedia{Pic: x})
	}
	for _, l := range st.Found.Languages {
		s.Languages = append(s.Languages, carLang{l})
	}
	if c.Site != "" {
		s.Links = append(s.Links, carLink{c.Site, "text/html"})
	}
	for i, w := range st.Found.Waves { // the air costs nothing to who listens: first the DAB, which sounds better
		s.Bearers = append(s.Bearers, carBearer{ID: waveAddress(w).Bearer, Cost: 20 + 10*b2i(w.Kind == "fm") + min(i, 9)})
	}
	for i, x := range e.foundStreams() {
		s.Bearers = append(s.Bearers, carBearer{x.URL, x.Type, x.Bitrate, 40 + i})
	}
	if st.Found.Country != "" {
		s.Country = &carLocation{st.Found.Country}
	}
	return s
}

// clipWord shortens a name where a word ends, when one does.
func clipWord(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > 0 && r[n] != ' ' {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}

// AboutStation is what the page of a station tells to the search engines, in their words: schema.org.
func (e *Engine) AboutStation() []byte {
	st, c, a := e.st.Load(), e.FoundCard(), e.app
	page := a.URL("/" + st.ShortName)
	r := map[string]any{"@type": "RadioStation", "@id": page + "#station", "name": st.Name, "url": page, "image": e.logoURL("600x600"), "logo": e.logoURL("600x600")}
	b := map[string]any{"@type": "RadioBroadcastService", "@id": page + "#service", "name": st.Name, "broadcastDisplayName": st.Name, "url": page, "logo": e.logoURL("600x600"), "broadcaster": map[string]string{"@id": page + "#station"}, "broadcastTimezone": st.Timezone}
	if d := cmp.Or(c.About, c.Short); d != "" {
		r["description"] = d
	}
	if st.Branding.Tagline != "" {
		r["slogan"] = st.Branding.Tagline
	}
	same := c.Socials
	if st.URL != "" {
		same = append([]string{st.URL}, same...)
	}
	if len(same) > 0 {
		r["sameAs"] = same
	}
	if c.City != "" || c.Country != "" {
		at := map[string]string{"@type": "PostalAddress"}
		if c.City != "" {
			at["addressLocality"] = c.City
		}
		if c.Country != "" {
			at["addressCountry"] = c.Country
		}
		r["address"] = at
	}
	if len(c.Languages) > 0 {
		b["inLanguage"] = c.Languages
	}
	if len(c.Genres) > 0 {
		b["hasBroadcastChannel"] = map[string]any{"@type": "RadioChannel", "broadcastServiceTier": "Free", "genre": c.Genres}
	}
	if len(c.Streams) > 0 {
		b["potentialAction"] = map[string]any{"@type": "ListenAction", "target": page}
	}
	l := []any{r, b}
	if np := e.NowPlaying(); np.Online && np.Now != nil && np.Now.Title != "" && !np.Live.Active {
		song := map[string]any{"@type": "MusicRecording", "name": np.Now.Title}
		if np.Now.Artist != "" {
			song["byArtist"] = map[string]string{"@type": "MusicGroup", "name": np.Now.Artist}
		}
		l = append(l, map[string]any{"@type": "BroadcastEvent", "name": cmp.Or(np.Now.Text, np.Now.Title), "isLiveBroadcast": true, "startDate": np.Now.StartedAt, "publishedOn": map[string]string{"@id": page + "#service"}, "workPerformed": song})
	}
	out, _ := json.Marshal(map[string]any{"@context": "https://schema.org", "@graph": l}) // Go writes < as \u003c, so nothing in it can close the tag
	return out
}
