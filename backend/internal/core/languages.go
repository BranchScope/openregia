package core

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// The show in other languages: an interpreter hears the station and talks, and their voice goes over it on an address of its own.
// See stream/over.go. Without an interpreter that address is the station, and while nobody listens nothing is encoded.

type languages struct {
	mu   sync.Mutex
	list []*language
}

type language struct {
	model.Language
	over *stream.Over
	now  *Interpreter
}

// Interpreter is who is talking in a language.
type Interpreter struct {
	Name  string
	Say   func(at int64, pcm []int16)
	leave func()
}

// LanguageView is what the listeners choose from.
type LanguageView struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Here bool   `json:"here"` // somebody is interpreting
}

// syncLanguages adds the addresses of the languages to those of the station.
func (e *Engine) syncLanguages(st *model.Station, want map[string]int, lazy map[string]*stream.Lazy) {
	var rows []model.Language
	if e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&rows).Error != nil {
		return
	}
	z := &e.languages
	z.mu.Lock()
	defer z.mu.Unlock()
	was := z.list
	z.list = nil
	kbps := 128
	if m := e.Mount(""); m != nil && m.Bitrate > 0 {
		kbps = min(max(m.Bitrate, 64), 192)
	}
	for _, r := range rows {
		l := &language{Language: r, over: &stream.Over{}}
		if i := slices.IndexFunc(was, func(x *language) bool { return x.ID == r.ID }); i >= 0 {
			l.over, l.now = was[i].over, was[i].now
			if was[i].KeyHash != r.KeyHash && l.now != nil { // another link: who had the old one goes out
				l.now.leave()
			}
		}
		l.over.Lower(math.Pow(10, -float64(r.Lower)/20))
		z.list = append(z.list, l)
		key := st.ShortName + "/" + r.Mount
		if _, taken := want[key]; taken || !st.IsEnabled {
			continue
		}
		x := e.lazy(st, "mp3", "")
		x.Own, x.Over = nil, l.over
		want[key], lazy[key] = kbps, x
	}
	for _, x := range was {
		if x.now != nil && !slices.ContainsFunc(z.list, func(l *language) bool { return l.ID == x.ID }) {
			x.now.leave()
		}
	}
}

// languageMount is the address of a language, nil when there is none with that name.
func (e *Engine) languageMount(name string) *model.Mount {
	z := &e.languages
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, l := range z.list {
		if l.Mount == name {
			return &model.Mount{StationID: e.id, Name: l.Mount, DisplayName: l.Name, Format: "mp3"}
		}
	}
	return nil
}

// Languages are those of the public page.
func (e *Engine) Languages() (out []LanguageView) {
	st := e.Current()
	z := &e.languages
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, l := range z.list {
		out = append(out, LanguageView{l.Name, e.app.URL("/listen/" + st.ShortName + "/" + l.Mount), l.now != nil})
	}
	return out
}

// ShowLanguages says how each one is doing.
func (e *Engine) ShowLanguages(list []*model.Language) {
	st := e.Current()
	_, per := e.app.Hub.Count(e.id)
	z := &e.languages
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, x := range list {
		x.URL, x.Listeners = e.app.URL("/listen/"+st.ShortName+"/"+x.Mount), per[st.ShortName+"/"+x.Mount].Total
		for _, l := range z.list {
			if l.ID == x.ID && l.now != nil {
				x.Here = l.now.Name
			}
		}
	}
}

// CheckLanguage puts one in order.
func (e *Engine) CheckLanguage(l *model.Language) error {
	l.Name = Clip(OneLine(l.Name), 30)
	if l.Name == "" {
		return i18n.Err("write_the_name_of_the_language")
	}
	if l.Mount = Slug(strings.TrimSpace(l.Mount)); l.Mount == "" {
		if l.Mount = Slug(l.Name); l.Mount == "" { // a name in letters that an address cannot have
			l.Mount = "language-" + strings.ToLower(Slug(Token(4)))
		}
	}
	if e.Mount(l.Mount) != nil {
		return i18n.Err("the_address_is_already_of_a_stream", "name", l.Mount)
	}
	var n int64
	if e.app.DB.Model(&model.Language{}).Where("station_id = ? AND mount = ? AND id <> ?", e.id, l.Mount, l.ID).Count(&n); n > 0 {
		return i18n.Err("there_is_already_a_language_there", "name", l.Mount)
	}
	l.Lower = min(max(l.Lower, 6), 60)
	if l.Key == "" {
		l.Key = Token(18)
	}
	l.KeyHash = HashToken(l.Key)
	return nil
}

// Interpret gives the word to somebody in a language, and takes it from who had it: the same person comes back like this after their
// line drops. hear gets the sound of the station as it leaves. gone is called when they have to go.
func (e *Engine) Interpret(ctx context.Context, key, name string, hear func(at int64, pcm []int16), gone func()) (l *model.Language, me *Interpreter, err error) {
	z := &e.languages
	z.mu.Lock()
	i := slices.IndexFunc(z.list, func(x *language) bool { return key != "" && x.KeyHash == HashToken(key) })
	if i < 0 {
		z.mu.Unlock()
		return nil, nil, i18n.Err("this_invitation_is_no_longer_valid")
	}
	x := z.list[i]
	before := x.now
	st := e.Current()
	master := func() *stream.Mount { return e.app.Hub.Mount(st.ShortName + "/" + masterMount) }
	m := master()
	if m == nil {
		z.mu.Unlock()
		return nil, nil, i18n.Err("the_station_is_off_turn")
	}
	_, done := x.over.Open(m) // from now on what is said is there for who comes to listen
	me = &Interpreter{Name: name, Say: x.over.Say}
	me.leave = sync.OnceFunc(func() { gone(); done() })
	x.now = me
	z.mu.Unlock()
	if before != nil {
		before.leave()
	}
	go e.safely(func() { stream.Hear(ctx, master, hear) })
	e.tellLanguages()
	return &x.Language, me, nil
}

// Hush ends what Interpret began.
func (e *Engine) Hush(me *Interpreter) {
	me.leave()
	z := &e.languages
	z.mu.Lock()
	mine := false
	for _, l := range z.list {
		if l.now == me {
			l.now, mine = nil, true
		}
	}
	z.mu.Unlock()
	if mine {
		e.tellLanguages()
	}
}

func (e *Engine) tellLanguages() {
	e.app.Bus.Publish(e.id, "nowplaying", e.NowPlaying(), true)
	e.app.Bus.Publish(e.id, "languages", nil, false)
}

// VoiceLate is how many seconds of the voice of an interpreter were lost since the last time.
func (e *Engine) VoiceLate(me *Interpreter) float64 {
	z := &e.languages
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, l := range z.list {
		if l.now == me {
			return l.over.Late().Seconds()
		}
	}
	return 0
}
