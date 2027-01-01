package core

import (
	"context"
	"regexp"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The automatic host: a synthetic voice that says what has just played and what comes next.

// extras are the pieces of a title nobody says aloud: "(feat. X)", "[Official Video]", "- 2011 Remaster".
var extras = regexp.MustCompile(`(?i)\s*[(\[][^)\]]*\b(feat|ft|with|official|video|audio|lyrics?|remaster(ed)?|version|edit|mix|live|mono|stereo|bonus)\b[^)\]]*[)\]]|\s+-\s+[^-]*\b(remaster(ed)?|version|edit|mono|stereo)\b[^-]*$`)

func sayable(s string) string {
	if t := strings.TrimSpace(extras.ReplaceAllString(s, "")); t != "" {
		s = t
	}
	return strings.TrimSpace(strings.NewReplacer("_", " ", "\"", "", "  ", " ").Replace(OneLine(s)))
}

// hostWays are how many ways there are to say each thing, so that it does not always sound the same.
var hostWays = map[string][]string{
	"before":  {i18n.Key("host_before_1"), i18n.Key("host_before_2"), i18n.Key("host_before_3")},
	"after":   {i18n.Key("host_after_1"), i18n.Key("host_after_2"), i18n.Key("host_after_3")},
	"both":    {i18n.Key("host_both_1"), i18n.Key("host_both_2")},
	"station": {i18n.Key("host_station_1"), i18n.Key("host_station_2"), i18n.Key("host_station_3")},
	"request": {i18n.Key("host_request_1"), i18n.Key("host_request_2")},
}

type hostSong struct{ Title, Artist, Asked string }

// HostWords makes up what to say. The turn picks a different way each time.
func (e *Engine) HostWords(h *model.HostConfig, turn int, was, next *hostSong, at time.Time) string {
	lang := "en"
	if v, ok := FindVoice(h.Voice); ok {
		lang = i18n.Match(v.Lang)
	}
	way := func(kind string, args ...any) string {
		w := hostWays[kind]
		return i18n.T(lang, w[(turn%3+turn/3+len(kind))%len(w)], args...) // each pair of sentences comes round after a long while
	}
	song := func(s *hostSong) bool { return s != nil && s.Title != "" && s.Artist != "" }
	name := e.st.Load().Name
	say := func(s string) string { return named(h.Voice, sayable(s), false) }
	stress := func(s string) string { return named(h.Voice, sayable(s), true) }
	var out []string
	before, after := h.Before && song(was), h.After && song(next)
	if before && (!after || turn%3 != 2) {
		out = append(out, way("before", "title", say(was.Title), "artist", say(was.Artist)))
	}
	// one thing more, never the same twice in a row
	var more []string
	for _, l := range h.Lines {
		if l = strings.TrimSpace(l); l != "" {
			more = append(more, strings.NewReplacer("{station}", name, "{time}", spokenTime(lang, at.In(e.Loc()))).Replace(l))
		}
	}
	if h.Station {
		more = append(more, way("station", "station", name))
	}
	if h.Clock {
		more = append(more, spokenTime(lang, at.In(e.Loc())))
	}
	if len(more) > 0 {
		out = append(out, more[turn%len(more)])
	}
	if h.Requests && next != nil && next.Asked != "" {
		out = append(out, way("request", "name", sayable(next.Asked)))
	}
	switch {
	case after && before && turn%3 == 2:
		out = append([]string{way("both", "title", say(was.Title), "artist", say(was.Artist), "next_title", stress(next.Title), "next_artist", say(next.Artist))}, out...)
	case after:
		out = append(out, way("after", "title", stress(next.Title), "artist", say(next.Artist)))
	}
	return strings.Join(out, " ")
}

// hostBreak prepares what the automatic host says between the tracks around it. The next one does not change any more:
// its name has been said.
func (e *Engine) hostBreak(q *model.QueueItem) (*model.Media, string, error) {
	var was, next *hostSong
	var follows uint
	var track *uint
	e.locked(func() {
		e.hostTurn++
		if n := e.now; n != nil && !n.Jingle && !n.Live {
			was = &hostSong{Title: n.Title, Artist: n.Artist}
		}
		found := false
		for _, r := range e.rows() {
			switch {
			case r.ID == q.ID:
				found = true
			case r.IsJingle || r.MediaID == nil:
			case !found:
				was = &hostSong{Title: r.Title, Artist: r.Artist}
			case next == nil:
				next, follows, track = &hostSong{Title: r.Title, Artist: r.Artist}, r.ID, r.MediaID
				if r.RequestID != nil {
					var s model.SongRequest
					if e.app.DB.Select("name").First(&s, *r.RequestID).Error == nil {
						next.Asked = s.Name
					}
				}
			}
		}
	})
	h := e.st.Load().Host
	text := e.HostWords(&h, e.hostTurn, was, next, q.PlayAt)
	ctx, cancel := context.WithTimeout(context.Background(), speakIn)
	defer cancel()
	file, err := e.speak(ctx, h.Voice, text, h.Speed)
	if err != nil {
		return nil, "", err
	}
	if follows != 0 {
		e.app.DB.Model(&model.QueueItem{}).Where("id = ? AND station_id = ?", follows, e.id).Update("manual", true)
	}
	m, said := e.voiceFile(file)
	if h.Vocals && track != nil && e.talkUp(m, said, *track) {
		return m, file, nil
	}
	if h.Over > 0 && m.Length > h.Over+1.5 { // its last words go over the beginning of the track
		at := m.Length - h.Over
		m.StartNext, m.Path = &at, VoiceDir+"/"
	}
	return m, file, nil
}

// CheckHost puts the settings of the automatic host in order.
func CheckHost(h *model.HostConfig) error {
	h.Every, h.Speed, h.Over = max(1, min(h.Every, 50)), max(0.5, min(h.Speed, 2)), max(0, min(h.Over, 8))
	lines := []string{}
	for _, l := range h.Lines {
		if l = strings.TrimSpace(short(OneLine(l), 300)); l != "" && len(lines) < 30 {
			lines = append(lines, l)
		}
	}
	h.Lines = lines
	if h.Days == nil {
		h.Days = []int{}
	}
	if _, ok := FindVoice(h.Voice); h.Enabled && !ok {
		return i18n.Err("choose_a_voice")
	}
	if h.Enabled && !h.Before && !h.After && !h.Station && !h.Clock && len(h.Lines) == 0 {
		return i18n.Err("choose_what_the_host_says")
	}
	return nil
}

// HostExample is what the host could say now, with the tracks of the station.
func (e *Engine) HostExample(h *model.HostConfig, turn int) string {
	var was, next *hostSong
	if n := e.OnAirNow(); n != nil && !n.Jingle && !n.Live {
		was = &hostSong{Title: n.Title, Artist: n.Artist}
	}
	for _, q := range e.Queue() {
		if q.IsJingle || q.MediaID == nil {
			continue
		}
		if was == nil {
			was = &hostSong{Title: q.Title, Artist: q.Artist}
		} else {
			next = &hostSong{Title: q.Title, Artist: q.Artist}
			break
		}
	}
	return e.HostWords(h, turn, was, next, time.Now())
}

// WakeHost has the voice ready: the first time it has to be downloaded, and there is no time for it between two tracks.
func (e *Engine) WakeHost() error {
	h := e.st.Load().Host
	if !h.Enabled && h.Voice == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(e.app.ctx, 50*time.Second)
	defer cancel()
	_, err := e.app.Speak(ctx, h.Voice, e.st.Load().Name+". "+time.Now().Format("15:04"), h.Speed)
	return err
}

// HostNow has the host talk after the track on air, out of its turn.
func (e *Engine) HostNow() error {
	h := e.st.Load().Host
	if _, ok := FindVoice(h.Voice); !ok {
		return i18n.Err("choose_a_voice")
	}
	if !e.app.BotsOn() {
		return i18n.Err("the_voice_needs_the_extra_container")
	}
	if err := e.WakeHost(); err != nil {
		return err
	}
	return e.PlayFirst([]*model.QueueItem{{Host: true, Title: e.app.T("automatic_host"), Duration: 7, IsJingle: true, Log: []string{i18n.Note("chosen_by_hand_next_track")}}}, false)
}
