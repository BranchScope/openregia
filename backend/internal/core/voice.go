package core

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The synthetic voice is the job of the optional container next to this one (bots/voice.py), because it needs Python.
// The voices come from the Piper project. Only those that may also be used by a commercial station are here. Each one is
// downloaded the first time somebody chooses it.

//go:embed voices.json
var voicesFile []byte

type Voice struct {
	Key       string `json:"key"`
	Lang      string `json:"lang"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	License   string `json:"license"`
	Ready     bool   `json:"ready"`
	Path      string `json:"path,omitempty"`
	MD5       string `json:"md5,omitempty"`
	ConfigMD5 string `json:"config_md5,omitempty"`
}

var voiceList = sync.OnceValues(func() (string, []Voice) {
	var f struct {
		Source string
		Voices []Voice
	}
	_ = json.Unmarshal(voicesFile, &f)
	return f.Source, f.Voices
})

type speech struct {
	mu      sync.Mutex
	seq     int
	jobs    map[int]*speechJob
	voices  sync.Mutex // one download at a time
	natural naturals
	came    chan struct{} // somebody has just asked for a text
}

type speechJob struct {
	ID    int     `json:"id"`
	Voice string  `json:"voice"` // addresses of its two files start with this
	Key   string  `json:"key"`
	Text  string  `json:"text"`
	Speed float64 `json:"speed"`
	Lang  string  `json:"lang,omitempty"` // of a natural voice, with its name and its mood
	Name  string  `json:"name,omitempty"`
	Tone  string  `json:"tone,omitempty"`
	Care  bool    `json:"care,omitempty"`
	// Within is how many seconds a voice that reads with care may take: who waits must have at least its first take.
	Within float64 `json:"within,omitempty"`
	// Soon tells that somebody waits for it now: a voice that is taking its time with another text stops choosing.
	Soon  bool `json:"soon,omitempty"`
	until time.Time
	done  chan error
	to    string
}

// Voices lists what an announcement can be read with.
func (a *App) Voices() []Voice {
	_, l := voiceList()
	out := slices.Clone(l)
	for i, v := range out {
		_, err := os.Stat(a.voicePath(v.Key))
		out[i].Ready, out[i].Path, out[i].MD5, out[i].ConfigMD5 = err == nil, "", "", ""
	}
	return out
}

func FindVoice(key string) (Voice, bool) {
	if lang, name, _, ok := naturalVoice(key); ok {
		return Voice{Key: key, Lang: lang, Name: name, Size: naturalFiles().size, License: naturalLicense}, true
	}
	_, l := voiceList()
	if i := slices.IndexFunc(l, func(v Voice) bool { return v.Key == key }); i >= 0 {
		return l[i], true
	}
	return Voice{}, false
}

func (a *App) voicePath(key string) string { return a.Path("voices", key+".onnx") }

// VoiceFile gives the container of the voice one of the files of a voice.
func (a *App) VoiceFile(name string) (string, bool) {
	if n, ok := strings.CutPrefix(name, "st3_"); ok {
		return a.naturalFilePath(n)
	}
	key, _, _ := strings.Cut(name, ".onnx")
	if _, ok := FindVoice(key); !ok || (name != key+".onnx" && name != key+".onnx.json") {
		return "", false
	}
	return a.Path("voices", name), true
}

// PrepareVoice downloads a voice, unless it is already here.
func (a *App) PrepareVoice(ctx context.Context, key string) error {
	v, ok := FindVoice(key)
	if !ok {
		return i18n.Err("choose_a_voice")
	}
	if _, _, _, ok := naturalVoice(key); ok {
		return a.prepareNatural(ctx)
	}
	a.speech.voices.Lock()
	defer a.speech.voices.Unlock()
	to := a.voicePath(key)
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	src, _ := voiceList()
	for _, f := range []struct{ ext, sum string }{{".json", v.ConfigMD5}, {"", v.MD5}} { // the voice itself last: once it is there, all is there
		if err := download(ctx, src+(&url.URL{Path: v.Path}).EscapedPath()+f.ext, to+f.ext, md5.New(), f.sum, 300<<20, nil); err != nil {
			return i18n.Err("the_voice_could_not_be_downloaded", "error", err.Error())
		}
	}
	return nil
}

// speakIn is how long the queue waits for a voice. It asks when the track before has just started, so there is time.
const speakIn = 25 * time.Second

// Speak reads a text aloud into a WAV file. The same text is read only once.
func (a *App) Speak(ctx context.Context, key, text string, speed float64) (string, error) {
	if text = strings.TrimSpace(text); text == "" {
		return "", i18n.Err("write_what_the_voice_should_say")
	}
	if speed < 0.5 || speed > 2 {
		speed = 1
	}
	lang, name, tone, natural := naturalVoice(key)
	if !natural {
		text = Plain(text)
	}
	id := sha256.Sum256([]byte(fmt.Sprintf("%s|%.2f|%s", key, speed, text)))
	to := a.Path("cache", "speech", hex.EncodeToString(id[:12])+".wav")
	if _, err := os.Stat(to); err == nil {
		now := time.Now()
		_ = os.Chtimes(to, now, now)
		return to, nil
	}
	if !a.BotsOn() {
		return "", i18n.Err("the_voice_needs_the_extra_container")
	}
	if err := a.PrepareVoice(ctx, key); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	a.cleanSpeech()
	s := &a.speech
	s.mu.Lock()
	s.seq++
	if s.jobs == nil {
		s.jobs = map[int]*speechJob{}
	}
	j := &speechJob{ID: s.seq, Key: key, Text: text, Speed: speed, Lang: lang, Name: name, Tone: tone, Care: withCare(key), done: make(chan error, 1), to: to}
	j.until, _ = ctx.Deadline()
	s.jobs[j.ID] = j
	if s.came != nil {
		close(s.came)
		s.came = nil
	}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.jobs, j.ID); s.mu.Unlock() }()
	select {
	case err := <-j.done:
		return to, err
	case <-ctx.Done():
		return "", i18n.Err("the_voice_did_not_answer")
	}
}

// speaking tells whether somebody is waiting for a voice.
func (a *App) speaking() bool {
	a.speech.mu.Lock()
	defer a.speech.mu.Unlock()
	return len(a.speech.jobs) > 0
}

// aside is for the works on the music that can wait: they stand still while a voice is being made, which has only a few seconds.
func (a *App) aside(ctx context.Context) context.Context { return audio.Aside(ctx, a.speaking) }

// cleanSpeech forgets what was said more than a day ago.
func (a *App) cleanSpeech() {
	l, _ := filepath.Glob(a.Path("cache", "speech", "*"))
	for _, p := range l {
		if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
			_ = os.Remove(p)
		}
	}
}

// AwaitSpeech returns as soon as somebody asks for a text, and in any case after t: the voice begins at once.
func (a *App) AwaitSpeech(ctx context.Context, t time.Duration) {
	s := &a.speech
	s.mu.Lock()
	if s.came == nil {
		s.came = make(chan struct{})
	}
	came := s.came
	s.mu.Unlock()
	select {
	case <-came:
		time.Sleep(20 * time.Millisecond) // the others that come with it
	case <-time.After(t):
	case <-ctx.Done():
	}
}

// NaturalSoon is where the natural voices are, if one of them is about to speak somewhere. Empty: nobody needs them.
func (a *App) NaturalSoon() string {
	if !a.naturalReady() || !slices.ContainsFunc(a.Engines(), (*Engine).voiceSoon) {
		return ""
	}
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	return inside + "/api/bots/voice/" + a.bots.token + "/st3_"
}

// careFor is how long the takes of a text may go on. The texts that wait together are read one after the other, and who waits goes
// away after left: a part of the time is for the trip.
func careFor(left time.Duration, always bool, texts int) float64 {
	const most = 100.0 // the container gives up after three minutes
	if always {
		return most
	}
	return max(1, min(most, left.Seconds()*0.6/float64(max(texts, 1))))
}

// SpeechWork is what the voice has to read now.
func (a *App) SpeechWork() []*speechJob {
	a.bots.mu.Lock()
	token := a.bots.token
	a.bots.mu.Unlock()
	a.speech.mu.Lock()
	defer a.speech.mu.Unlock()
	out := []*speechJob{}
	for _, job := range a.speech.jobs {
		j := *job // the answer is written later, when somebody else may be asking too
		j.Voice = inside + "/api/bots/voice/" + token + "/" + url.PathEscape(j.Key)
		if j.Name != "" {
			j.Voice = inside + "/api/bots/voice/" + token + "/st3_"
		}
		left, always := time.Until(j.until), j.until.IsZero()
		if j.Care {
			j.Within = careFor(left, always, len(a.speech.jobs))
		}
		j.Soon = !always && left < 2*speakIn
		out = append(out, &j)
	}
	return out
}

// Spoken receives the sound of a text, or what went wrong.
func (a *App) Spoken(id int, sound io.Reader, wrong string) error {
	a.speech.mu.Lock()
	j := a.speech.jobs[id]
	a.speech.mu.Unlock()
	if j == nil {
		return nil // too late, or already done
	}
	finish := func(err error) error {
		select {
		case j.done <- err:
		default:
		}
		return err
	}
	if wrong == "memory" {
		return finish(i18n.Err("the_natural_voices_need_memory"))
	}
	if wrong != "" {
		return finish(errors.New(wrong))
	}
	tmp := j.to + "." + strconv.Itoa(id)
	f, err := os.Create(tmp)
	if err != nil {
		return finish(err)
	}
	_, err = io.Copy(f, io.LimitReader(sound, 60<<20))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, j.to)
	}
	return finish(err)
}

// ---------------------------------------------------------------- the time and the weather

// Announce prepares what an announcement says if it goes on air at that moment.
func (e *Engine) Announce(ctx context.Context, n *model.Announcement, at time.Time) (text, file string, err error) {
	parts := e.parts(ctx, n, at)
	text = strings.Join(parts, " ")
	if strings.Contains(n.Text, "{news}") {
		file, err = e.bulletin(ctx, n, parts)
	} else {
		file, err = e.speak(ctx, n.Voice, text, n.Speed)
	}
	return
}

// PlayAnnouncement has an announcement read out of its time. The voice is ready before anything changes on air.
func (e *Engine) PlayAnnouncement(ctx context.Context, n *model.Announcement, now bool) error {
	if !e.Running() {
		return i18n.Err("the_station_isnt_on_air")
	}
	if _, _, err := e.Announce(ctx, n, time.Now()); err != nil {
		return err
	}
	q := announceItem(n)
	q.Log = []string{i18n.Note("chosen_by_hand_next_track")}
	if now {
		q.Log = []string{i18n.Note("chosen_by_hand_right_away")}
	}
	return e.PlayFirst([]*model.QueueItem{q}, now && !e.isLive())
}

var sentence = regexp.MustCompile(`[^.!?。！？]+[.!?。！？]*\s*`)

const (
	MaxCities = 5 // in one announcement
	part      = "\x00"
)

// Words fills in the text of an announcement. The sentences about a city are said for each of them, and left out for
// those without a forecast.
func (e *Engine) Words(ctx context.Context, n *model.Announcement, at time.Time) string {
	return strings.Join(e.parts(ctx, n, at), " ")
}

// parts does the same, with every headline of the news on its own.
func (e *Engine) parts(ctx context.Context, n *model.Announcement, at time.Time) []string {
	lang := "en"
	if v, ok := FindVoice(n.Voice); ok {
		lang = i18n.Match(v.Lang)
	}
	at = at.In(e.Loc())
	known := []string{"{station}", e.st.Load().Name, "{time}.", spokenTime(lang, at), "{time}", spokenTime(lang, at), "{day}", i18n.T(lang, []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}[at.Weekday()])}
	cities := n.Cities
	if len(cities) == 0 && n.City != "" {
		cities = []model.Place{{Name: n.City, Lat: n.Lat, Lon: n.Lon}}
	}
	text := strings.NewReplacer(known...).Replace(n.Text) // first of all: "It's 3:05 PM." is a sentence of its own
	if strings.Contains(text, "{news}") {
		news := e.app.News(ctx, n)
		if len(news) == 0 {
			return nil // a news bulletin without news is not worth the listeners' time
		}
		text = strings.ReplaceAll(text, "{news}", part+strings.Join(news, part)+part)
	}
	forecast := strings.Contains(n.Text, "{degrees}") || strings.Contains(n.Text, "{sky}")
	each := []*strings.Replacer{}
	for _, p := range cities[:min(len(cities), MaxCities)] {
		r := []string{"{city}", p.Name}
		if forecast {
			w, err := e.app.weather(ctx, p.Lat, p.Lon)
			if err != nil {
				continue
			}
			r = append(r, "{degrees}", strconv.Itoa(w.Degrees), "{sky}", i18n.T(lang, w.Sky))
		}
		each = append(each, strings.NewReplacer(r...))
	}
	out, about := "", "" // about: sentences on a city, one after the other
	flush := func() {
		for _, r := range each {
			if about != "" {
				out = strings.TrimSpace(out) + " " + r.Replace(about)
			}
		}
		about = ""
	}
	for _, s := range sentence.FindAllString(text, -1) {
		if strings.Contains(s, "{degrees}") || strings.Contains(s, "{sky}") || strings.Contains(s, "{city}") {
			about += s
			continue
		}
		flush()
		out += s
	}
	flush()
	l := []string{}
	for _, s := range strings.Split(out, part) {
		if s = strings.TrimSpace(s); s != "" {
			l = append(l, s)
		}
	}
	return l
}

// spokenTime says the time the way people do: "It's 3:05 PM", "Sono le 15 e 5".
func spokenTime(lang string, at time.Time) string {
	id := i18n.Key("it_is_hour_minute")
	h := at.Hour()
	switch {
	case h%12 == 1 && at.Minute() == 0 && h == 1:
		id = i18n.Key("it_is_one_oclock")
	case h == 1:
		id = i18n.Key("it_is_one_minute")
	case at.Minute() == 0:
		id = i18n.Key("it_is_hour_oclock")
	}
	return i18n.T(lang, id, "hour", h, "minute", at.Minute(), "clock", at.Format("3:04 PM"))
}

type weather struct {
	Degrees int
	Sky     string // id of its description
	at      time.Time
}

type weathers struct {
	mu   sync.Mutex
	seen map[string]weather
	slow time.Time // when it last took too long
}

// The forecast comes from the Norwegian Meteorological Institute: the whole world, free for everybody, no key.
var weatherAddress = "https://api.met.no/weatherapi/locationforecast/2.0/compact"

func (a *App) weather(ctx context.Context, lat, lon float64) (weather, error) {
	key := fmt.Sprintf("?lat=%.2f&lon=%.2f", lat, lon)
	a.weathers.mu.Lock()
	defer a.weathers.mu.Unlock()
	if w, ok := a.weathers.seen[key]; ok && time.Since(w.at) < 20*time.Minute {
		return w, nil
	}
	if time.Since(a.weathers.slow) < time.Minute { // the next city would wait as long, and the voice would come too late
		return weather{}, context.DeadlineExceeded
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var f struct {
		Properties struct {
			Timeseries []struct {
				Time time.Time
				Data struct {
					Instant struct {
						Details struct {
							Temperature float64 `json:"air_temperature"`
						}
					}
					Next1 struct {
						Summary struct {
							Symbol string `json:"symbol_code"`
						}
					} `json:"next_1_hours"`
				}
			}
		}
	}
	if err := getJSON(ctx, weatherAddress+key, &f); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			a.weathers.slow = time.Now()
		}
		return weather{}, err
	}
	for i, t := range f.Properties.Timeseries {
		if i+1 < len(f.Properties.Timeseries) && f.Properties.Timeseries[i+1].Time.Before(time.Now()) {
			continue
		}
		w := weather{Degrees: int(math.Round(t.Data.Instant.Details.Temperature)), Sky: skyID(t.Data.Next1.Summary.Symbol), at: time.Now()}
		if a.weathers.seen == nil {
			a.weathers.seen = map[string]weather{}
		}
		a.weathers.seen[key] = w
		return w, nil
	}
	return weather{}, errors.New("no forecast")
}

// skyID turns the symbol of the forecast, such as "lightrainshowers_day", into the id of a description.
func skyID(s string) string {
	has := func(w string) bool { return strings.Contains(s, w) }
	switch {
	case has("thunder"):
		return i18n.Key("sky_thunderstorms")
	case has("sleet"):
		return i18n.Key("sky_sleet")
	case has("snow"):
		return i18n.Key("sky_snow")
	case has("lightrain"):
		return i18n.Key("sky_light_rain")
	case has("heavyrain"):
		return i18n.Key("sky_heavy_rain")
	case has("rain"):
		return i18n.Key("sky_rain")
	case has("fog"):
		return i18n.Key("sky_fog")
	case has("partlycloudy"):
		return i18n.Key("sky_partly_cloudy")
	case has("cloudy"):
		return i18n.Key("sky_cloudy")
	case has("fair"):
		return i18n.Key("sky_mostly_clear")
	}
	return i18n.Key("sky_clear")
}

type Place = model.Place

var placesAddress = "https://nominatim.openstreetmap.org/search"

// Places looks for a city by name, on OpenStreetMap.
func (a *App) Places(ctx context.Context, name, lang string) ([]Place, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var l []struct {
		Name    string
		Display string `json:"display_name"`
		Lat     string
		Lon     string
	}
	q := url.Values{"q": {name}, "format": {"jsonv2"}, "limit": {"6"}, "featureType": {"settlement"}, "accept-language": {lang}}
	if err := getJSON(ctx, placesAddress+"?"+q.Encode(), &l); err != nil {
		return nil, err
	}
	out := []Place{}
	for _, p := range l {
		x := Place{Name: p.Name, Full: p.Display}
		x.Lat, _ = strconv.ParseFloat(p.Lat, 64)
		x.Lon, _ = strconv.ParseFloat(p.Lon, 64)
		out = append(out, x)
	}
	return out, nil
}

func getJSON(ctx context.Context, from string, to any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version+" (+https://github.com/BranchScope/openregia)")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return errors.New(r.Status)
	}
	return json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(to)
}

// announcement prepares the sound of an item of the queue that somebody has to read.
func (e *Engine) announcement(q *model.QueueItem) (*model.Media, string, error) {
	var n model.Announcement
	if err := e.app.DB.First(&n, *q.AnnounceID).Error; err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), speakIn)
	defer cancel()
	_, file, err := e.Announce(ctx, &n, q.PlayAt)
	if err != nil {
		return nil, "", err
	}
	m, _ := e.voiceFile(file)
	return m, file, nil
}
