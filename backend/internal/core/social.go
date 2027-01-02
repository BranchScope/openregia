package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// An episode, a short video or a poster goes to YouTube, Telegram and Mastodon together, each with its own words. The station uses its own
// keys, and nothing leaves before somebody has said yes to those words, in those places.

// outgoing is what is leaving now. What is heavy goes one at a time, because the line is the one the listeners use; a picture does not wait for it.
type outgoing struct {
	lanes [2]lane // pictures, and the rest
	mu    sync.Mutex
	keys  map[uint]accessKey // of Google: they last an hour
	codes map[string]*googleCode
}

type lane struct {
	turn sync.Mutex
	next atomic.Int64 // when there is something to do, in seconds. 0: have a look
	post uint         // the one that is leaving
	stop context.CancelFunc
	over chan struct{} // closes when it has ended
}

const (
	never      = math.MaxInt64
	uploadPace = 2 << 20        // bytes a second: the rest of the line stays for who listens
	tooLate    = 24 * time.Hour // a server that was off does not publish old news by itself
	postFuture = 366 * 24 * time.Hour
)

// pauses are between one attempt and the next, when a place does not answer.
var pauses = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 6 * time.Hour, 6 * time.Hour}

var (
	// PlatformNames are the places there are, as they call themselves.
	PlatformNames = map[string]string{"youtube": "YouTube", "telegram": "Telegram", "mastodon": "Mastodon"}
	visibilities  = map[string][]string{"youtube": {"public", "unlisted", "private"}, "mastodon": {"public", "unlisted", "private"}, "telegram": {""}}
	webAddress    = regexp.MustCompile(`https?://[^\s]+`)
)

// notYet is for what has to wait for a moment that is known.
type notYet struct {
	error
	at time.Time
}

// unsure is for what may have arrived: nobody can tell from here.
type unsure struct{ error }

// shut is for an account that needs a person: the key was taken back, the bot was thrown out.
type shut struct{ error }

func (e notYet) Unwrap() error { return e.error }
func (e unsure) Unwrap() error { return e.error }
func (e shut) Unwrap() error   { return e.error }

// ---------------------------------------------------------------- what is published

// Subject is what a post is about, as it is now.
type Subject struct {
	Title  string     `json:"title"`
	Line   string     `json:"line"` // the podcast, the show
	URL    string     `json:"url"`
	Length float64    `json:"length"` // 0: it has neither sound nor video
	Until  *time.Time `json:"until"`  // it comes out then, and not before
	Music  bool       `json:"music"`  // the words written from it say that there is some
	Guests []string   `json:"guests"` // who said no, or has not answered yet

	about   string
	marks   []model.Chapter
	placard *Placard
	clip    *model.Clip
	episode *model.Episode
}

// Subject looks for it. One that is not ready to be published is an error that says why.
func (a *App) Subject(station uint, about, lang string) (*Subject, error) {
	e := a.Engine(station)
	st := e.Station()
	if id, ok := strings.CutPrefix(about, "clip-"); ok {
		var c model.Clip
		n, _ := strconv.ParseUint(id, 10, 32)
		if err := a.DB.Where("station_id = ? AND id = ?", station, n).First(&c).Error; err != nil {
			return nil, err
		}
		if c.Status != "ready" {
			return nil, i18n.Err("wait_until_the_video_is_ready")
		}
		s := &Subject{Title: cmp.Or(c.Title, st.Name), Line: st.Name, clip: &c, Length: c.To - c.From + 0.5}
		var l model.LiveSession
		var sh model.Show
		if st.EnablePublicPage {
			s.URL = a.URL("/" + st.ShortName)
		}
		if a.DB.Select("id", "streamer_id").First(&l, c.SessionID).Error == nil &&
			a.DB.Where("station_id = ? AND streamers @> ?::jsonb", station, fmt.Sprintf("[%d]", l.StreamerID)).Order("id").Limit(1).Find(&sh).RowsAffected > 0 {
			s.Line = sh.Name
			if st.EnablePublicPage && sh.IsEnabled {
				s.URL = a.URL("/" + st.ShortName + "/show/" + utoa(sh.ID))
			}
		}
		if t, _ := a.TranscriptOf(c.SessionID); t != nil {
			s.Music = slices.ContainsFunc(t.Phrases, func(p Phrase) bool { return p.Music && p.To > c.From && p.From < c.To })
		}
		s.Guests = a.saidNo(station, c.SessionID, "clips")
		return s, nil
	}
	p, err := a.Placard(station, about, lang)
	if err != nil {
		return nil, err
	}
	s := &Subject{Title: p.Title, Line: p.Line, URL: p.URL, about: p.about, placard: p}
	if p.when = p.When; p.Starts != nil && p.When == p.Usual.When && !p.Canceled { // the picture of a show says "Today", but the words stay there
		p.when = theDay(lang, p.Starts.In(e.Loc()))
	}
	if p.Kind == "episode" {
		ep := p.episode
		if ep.MediaPath == "" && ep.MediaID == nil {
			return nil, i18n.Err("this_episode_has_no_sound_yet")
		}
		s.episode, s.Length, s.marks = ep, ep.Length, Marks(ep)
		if ep.PublishAt != nil && ep.PublishAt.After(time.Now()) {
			s.Until = ep.PublishAt
		}
		key := episodeKey(ep.ID)
		if ep.RecordingID != nil {
			key = recordingKey(*ep.RecordingID)
			s.Guests = a.saidNo(station, *ep.RecordingID, "podcast")
		}
		if t, _ := a.transcript(key); t != nil {
			s.Music = slices.ContainsFunc(t.Phrases, func(p Phrase) bool { return p.Music })
		}
	}
	return s, nil
}

// saidNo are the guests of a show who do not want this use of their voice, or who have not answered.
func (a *App) saidNo(station, session uint, use string) []string {
	var out []string
	if a.Against(station, session, use) == 0 {
		return nil
	}
	for _, g := range a.GuestsIn(station, []uint{session})[session] {
		if g.Waiting || slices.Contains(g.No, use) {
			out = append(out, g.Name)
		}
	}
	return out
}

// Ways are what can be sent to a place about something. The first is the usual one. None: that place does not take it.
func (s *Subject) Ways(c *model.SocialAccount) []string {
	switch {
	case s.clip != nil:
		return []string{"video"}
	case s.episode == nil && c.Kind == "youtube":
		return nil // YouTube lets only its own page publish pictures
	case s.episode == nil:
		return []string{"picture"}
	case c.Kind == "youtube":
		return []string{"video"}
	case soundFits(s.Length, c) && c.Kind == "telegram":
		return []string{"sound", "picture"}
	case soundFits(s.Length, c):
		return []string{"picture", "sound"}
	}
	return []string{"picture"}
}

// ---------------------------------------------------------------- the words

// Letters counts a text like the place it goes to.
func Letters(kind string, l model.SocialLimits, text string) int {
	switch kind {
	case "youtube": // bytes
		return len(text)
	case "telegram":
		return len(utf16.Encode([]rune(text)))
	}
	n := utf8.RuneCountInString(text)
	if l.Link > 0 {
		for _, u := range webAddress.FindAllString(text, -1) {
			n += l.Link - utf8.RuneCountInString(u)
		}
	}
	return n
}

// Words proposes what to write in a place.
func (s *Subject) Words(c *model.SocialAccount, lang string) (title, text string) {
	parts := []string{}
	add := func(t string) {
		if t = strings.TrimSpace(t); t != "" {
			parts = append(parts, t)
		}
	}
	if c.Kind == "youtube" {
		title = short(strings.NewReplacer("<", "", ">", "").Replace(s.Title), 100)
	} else {
		add(s.Title)
	}
	if s.placard != nil && s.placard.Kind != "episode" {
		add(strings.Trim(s.placard.when+"\n"+s.Line, "\n"))
	}
	tail := []string{}
	if s.URL != "" {
		tail = append(tail, s.URL)
	}
	if m := chapterList(s.marks); c.Kind == "youtube" && m != "" {
		tail = append(tail, m)
	}
	about := strings.TrimSpace(Clean(NoTags(s.about)))
	whole := func(about string) string {
		l := slices.Clone(parts)
		if about != "" {
			l = append(l, about)
		}
		t := strings.Join(append(l, tail...), "\n\n")
		if c.Kind == "youtube" {
			t = strings.NewReplacer("<", "", ">", "").Replace(t)
		}
		return t
	}
	for Letters(c.Kind, c.Limits, whole(about)) > c.Limits.Text && about != "" { // it gets shorter at the end of a word
		cut := []rune(strings.TrimSuffix(about, "…"))
		cut = cut[:len(cut)*9/10]
		about = string(cut)
		if i := strings.LastIndexAny(about, " \n"); i > 0 {
			about = strings.TrimRight(about[:i], " \n,;:.")
		} else {
			about = ""
		}
		if about != "" {
			about += "…"
		}
	}
	return title, whole(about)
}

// chapterList writes the chapters as YouTube wants them: from 0:00, three at least, ten seconds each.
func chapterList(l []model.Chapter) string {
	if len(l) < 3 || l[0].At >= 1 {
		return ""
	}
	out := []string{}
	for i, c := range l {
		if i > 0 && c.At-l[i-1].At < 10 {
			return ""
		}
		n := int(c.At)
		at := fmt.Sprintf("%d:%02d", n/60%60, n%60)
		if n >= 3600 {
			at = fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
		}
		out = append(out, at+" "+c.Title)
	}
	return strings.Join(out, "\n")
}

var (
	lineTags = regexp.MustCompile(`(?i)<(br|/p|/div|/li)\s*/?>`)
	anyTag   = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	manyRows = regexp.MustCompile(`\n{3,}`)
)

// NoTags takes the formatting away from a description that came from another program.
func NoTags(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	s = anyTag.ReplaceAllString(lineTags.ReplaceAllString(s, "\n"), "")
	s = strings.NewReplacer("&nbsp;", " ", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&amp;", "&").Replace(s)
	return manyRows.ReplaceAllString(s, "\n\n")
}

// ---------------------------------------------------------------- posts

// DraftPost prepares a post with words for every account, or finds the one that was being prepared.
func (a *App) DraftPost(station uint, about, lang, by string) (*model.Post, error) {
	s, err := a.Subject(station, about, lang)
	if err != nil {
		return nil, err
	}
	var p model.Post
	if a.DB.Where("station_id = ? AND about = ? AND state = ?", station, about, model.PostDraft).Order("id DESC").Limit(1).Find(&p).RowsAffected == 0 {
		p = model.Post{StationID: station, About: about, Title: s.Title, Lang: lang, Shape: "square", State: model.PostDraft, By: by, CreatedAt: time.Now(), At: s.Until}
		if err := a.DB.Create(&p).Error; err != nil {
			return nil, err
		}
	}
	return &p, a.FillPost(&p, s)
}

// FillPost gives a draft a part for every account there is now.
func (a *App) FillPost(p *model.Post, s *Subject) error {
	if err := a.DB.Where("post_id = ?", p.ID).Order("id").Find(&p.Parts).Error; err != nil || p.State != model.PostDraft {
		return err
	}
	l, err := a.SocialAccounts(p.StationID)
	if err != nil {
		return err
	}
	parts := []model.PostPart{}
	for i := range l {
		c := &l[i]
		ways := s.Ways(c)
		at := slices.IndexFunc(p.Parts, func(x model.PostPart) bool { return x.AccountID == c.ID })
		switch {
		case ways == nil:
			continue
		case at < 0:
			x := model.PostPart{PostID: p.ID, AccountID: c.ID, Kind: c.Kind, Name: c.Name, On: c.Error == "", Visibility: c.Visibility, With: ways[0]}
			x.Title, x.Text = s.Words(c, p.Lang)
			if err := a.DB.Create(&x).Error; err != nil {
				return err
			}
			parts = append(parts, x)
		default:
			if !slices.Contains(ways, p.Parts[at].With) {
				p.Parts[at].With = ways[0]
			}
			parts = append(parts, p.Parts[at])
		}
	}
	for _, x := range p.Parts { // of an account that is not there any more
		if !slices.ContainsFunc(l, func(c model.SocialAccount) bool { return c.ID == x.AccountID }) {
			a.DB.Delete(&x)
		}
	}
	p.Parts = parts
	return nil
}

// CheckPart says what is wrong with a part before it can leave.
func (s *Subject) CheckPart(x *model.PostPart, c *model.SocialAccount) error {
	name := PlatformNames[c.Kind]
	x.Title, x.Text = OneLine(x.Title), strings.TrimSpace(Clean(x.Text))
	switch {
	case !slices.Contains(s.Ways(c), x.With):
		return i18n.Err("name_does_not_take_this", "name", name)
	case !slices.Contains(visibilities[c.Kind], x.Visibility):
		return i18n.Err("unknown_visibility")
	case c.Kind == "youtube" && x.Title == "":
		return i18n.Err("youtube_needs_a_title")
	case c.Kind == "youtube" && utf8.RuneCountInString(x.Title) > 100:
		return i18n.Err("the_title_is_too_long_for", "name", name, "n", 100)
	case c.Kind == "youtube" && strings.ContainsAny(x.Title+x.Text, "<>"):
		return i18n.Err("youtube_does_not_take_these_signs")
	case Letters(c.Kind, c.Limits, x.Text) > c.Limits.Text:
		return i18n.Err("the_text_is_too_long_for", "name", name, "n", c.Limits.Text)
	}
	return nil
}

// Doubts are what whoever says yes has to have read: each one is answered apart.
func (s *Subject) Doubts(p *model.Post) []string {
	out := []string{}
	if slices.ContainsFunc(p.Parts, func(x model.PostPart) bool { return x.On && x.With != "picture" }) {
		out = append(out, "music")
		if len(s.Guests) > 0 {
			out = append(out, "guests")
		}
	}
	return out
}

// ApprovePost is the yes. From here on it leaves by itself, at its time.
func (a *App) ApprovePost(p *model.Post, by string, sure []string) error {
	if p.State != model.PostDraft {
		return i18n.Err("this_post_has_already_its_yes")
	}
	s, err := a.Subject(p.StationID, p.About, p.Lang)
	if err != nil {
		return err
	}
	if err := a.FillPost(p, s); err != nil {
		return err
	}
	on := 0
	for i := range p.Parts {
		x := &p.Parts[i]
		if !x.On {
			continue
		}
		c, err := a.SocialAccount(p.StationID, x.AccountID)
		if err != nil {
			return err
		}
		if c.Error != "" {
			return i18n.Err("connect_name_again_first", "name", c.Name)
		}
		if err := s.CheckPart(x, c); err != nil {
			return err
		}
		if err := a.DB.Model(x).Select("Title", "Text", "With").Updates(x).Error; err != nil { // as the check has tidied them
			return err
		}
		on++
	}
	if on == 0 {
		return i18n.Err("choose_where_it_goes")
	}
	for _, d := range s.Doubts(p) {
		if !slices.Contains(sure, d) {
			return i18n.Err(map[string]string{"music": i18n.Key("say_that_you_may_publish_the_music"), "guests": i18n.Key("say_that_the_guests_agree")}[d])
		}
	}
	now := time.Now()
	if p.At != nil && p.At.Before(now) {
		p.At = nil
	}
	p.State, p.ApprovedBy, p.ApprovedAt, p.Title = model.PostReady, by, &now, s.Title
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		q := tx.Model(p).Where("state = ?", model.PostDraft).Select("State", "ApprovedBy", "ApprovedAt", "At", "Title").Updates(p)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 { // two people at once: one yes is enough
			return i18n.Err("this_post_has_already_its_yes")
		}
		var l []model.PostPart
		if err := tx.Where("post_id = ?", p.ID).Find(&l).Error; err != nil {
			return err
		}
		for _, x := range p.Parts { // the yes is to these words, not to what somebody else wrote meanwhile
			if !slices.ContainsFunc(l, func(y model.PostPart) bool {
				return y.ID == x.ID && y.On == x.On && (!x.On || y.Title == x.Title && y.Text == x.Text && y.Visibility == x.Visibility && y.With == x.With)
			}) {
				return i18n.Err("somebody_changed_it_meanwhile")
			}
		}
		return tx.Model(&model.PostPart{}).Where("post_id = ? AND is_on", p.ID).Updates(map[string]any{"state": model.PartWaiting, "error": "", "tries": 0, "progress": 0, "next_at": nil, "first_at": nil}).Error
	})
	if err != nil {
		p.State = model.PostDraft
		return err
	}
	a.PostsChanged()
	return nil
}

// StopPost takes the yes back, for what has not left yet. What is already there stays there.
func (a *App) StopPost(p *model.Post) error {
	if err := a.DB.Model(p).Update("state", model.PostDraft).Error; err != nil { // from now on none of its parts begins
		return err
	}
	o := &a.outgoing
	var wait []chan struct{}
	o.mu.Lock()
	for i := range o.lanes {
		if l := &o.lanes[i]; l.post == p.ID {
			l.stop()
			wait = append(wait, l.over)
		}
	}
	o.mu.Unlock()
	for _, over := range wait {
		<-over
	}
	if err := a.DB.Where("post_id = ?", p.ID).Order("id").Find(&p.Parts).Error; err != nil {
		return err
	}
	gone := slices.ContainsFunc(p.Parts, func(x model.PostPart) bool { return x.State == model.PartSent || x.State == model.PartUnsure })
	for i := range p.Parts {
		x := &p.Parts[i]
		if x.State == model.PartSent || x.State == model.PartUnsure || x.State == "" {
			continue
		}
		a.dropPart(x)
		x.State, x.Session, x.Progress, x.NextAt, x.On = "", "", 0, nil, !gone
		if err := a.DB.Model(x).Select("State", "Session", "Progress", "NextAt", "On").Updates(x).Error; err != nil {
			return err
		}
	}
	p.State = model.PostDone
	if !gone {
		p.State, p.ApprovedAt, p.ApprovedBy = model.PostDraft, nil, ""
	}
	return a.DB.Model(p).Select("State", "ApprovedAt", "ApprovedBy").Updates(p).Error
}

// AgainPart tries once more what did not leave, or what nobody knows whether it left: then whoever asks has looked.
func (a *App) AgainPart(p *model.Post, x *model.PostPart) error {
	if x.State != model.PartError && x.State != model.PartUnsure {
		return i18n.Err("this_part_is_not_waiting_for_you")
	}
	if c, err := a.SocialAccount(p.StationID, x.AccountID); err != nil {
		return i18n.Err("this_account_is_not_there_any_more")
	} else if c.Error != "" {
		return i18n.Err("connect_name_again_first", "name", c.Name)
	}
	x.State, x.Error, x.Tries, x.NextAt, x.FirstAt = model.PartWaiting, "", 0, nil, nil
	q := a.DB.Model(x).Where("state IN ?", []string{model.PartError, model.PartUnsure}).Select("State", "Error", "Tries", "NextAt", "FirstAt").Updates(x)
	if q.Error != nil {
		return q.Error
	}
	if q.RowsAffected == 0 { // pressed twice
		return i18n.Err("this_part_is_not_waiting_for_you")
	}
	if err := a.DB.Model(p).Updates(map[string]any{"state": model.PostReady, "at": nil, "approved_at": time.Now()}).Error; err != nil {
		return err
	}
	a.PostsChanged()
	return nil
}

func (a *App) DeletePost(p *model.Post) error {
	if p.State == model.PostReady {
		return i18n.Err("first_stop_it")
	}
	for i := range p.Parts {
		a.dropPart(&p.Parts[i])
	}
	return a.DB.Delete(p).Error
}

// PostsChanged makes the sender have a look now.
func (a *App) PostsChanged() {
	for i := range a.outgoing.lanes {
		a.outgoing.lanes[i].next.Store(0)
	}
	a.With(a.ctx).sendPosts() // what it writes is not part of what this person is doing
}

// ---------------------------------------------------------------- sending

// sendPosts runs every minute, and as soon as somebody says yes. Without anything to send it only looks at the time.
func (a *App) sendPosts() {
	for i := range a.outgoing.lanes {
		if time.Now().Unix() >= a.outgoing.lanes[i].next.Load() {
			go func() {
				defer caught("posts")
				a.sendLane(&a.outgoing.lanes[i], i == 0)
			}()
		}
	}
}

func (a *App) sendLane(l *lane, pictures bool) {
	for a.ctx.Err() == nil && !a.Passive() && time.Now().Unix() >= l.next.Load() {
		if !l.turn.TryLock() { // who is sending looks again at the end
			return
		}
		func() {
			defer l.turn.Unlock()
			l.next.Store(never)
			sent, next := a.sendOne(l, pictures)
			if sent {
				next = 0
			}
			l.next.CompareAndSwap(never, next) // somebody may have said yes meanwhile
		}()
	}
}

// sendOne sends the first part whose time has come. If there is none, it says when to look again.
func (a *App) sendOne(way *lane, pictures bool) (sent bool, next int64) {
	var l []model.PostPart
	if err := a.DB.Joins("JOIN posts ON posts.id = post_parts.post_id AND posts.state = ?", model.PostReady).Where("post_parts.is_on AND post_parts.state IN ?", []string{model.PartWaiting, model.PartMaking, model.PartSending}).Where("(post_parts.sends = 'picture') = ?", pictures).
		Order("post_parts.id").Limit(500).Find(&l).Error; err != nil {
		return false, time.Now().Add(time.Minute).Unix()
	}
	posts := map[uint]*model.Post{}
	next = never
	for i := range l {
		x := &l[i]
		p := posts[x.PostID]
		if p == nil {
			p = new(model.Post)
			if a.DB.First(p, x.PostID).Error != nil {
				continue
			}
			posts[x.PostID] = p
		}
		at := time.Time{}
		if p.At != nil {
			at = *p.At
		}
		if x.NextAt != nil && x.NextAt.After(at) {
			at = *x.NextAt
		}
		if at.After(time.Now()) {
			next = min(next, at.Unix()+1)
			continue
		}
		a.sendPart(way, p, x)
		return true, 0
	}
	return false, next
}

// sendPart sends one and writes down how it went.
func (a *App) sendPart(way *lane, p *model.Post, x *model.PostPart) {
	ctx, stop := context.WithTimeout(a.ctx, 6*time.Hour)
	defer stop()
	o := &a.outgoing
	o.mu.Lock()
	way.post, way.stop, way.over = p.ID, stop, make(chan struct{})
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		close(way.over)
		way.post, way.stop, way.over = 0, nil, nil
		o.mu.Unlock()
	}()
	var still int64
	if a.DB.Model(&model.Post{}).Where("id = ? AND state = ?", p.ID, model.PostReady).Count(&still); still == 0 { // stopped a moment ago
		return
	}
	cut := x.State == model.PartSending // the server went off in the middle of it
	save := func(cols ...any) {
		a.DB.Model(x).Select(cols[0], cols[1:]...).Updates(x)
		a.Bus.Publish(p.StationID, "posts", p.ID, false)
	}
	if x.FirstAt == nil {
		x.FirstAt = new(time.Now())
		save("FirstAt")
	}
	err := a.tryPart(ctx, p, x, cut, save)
	if ctx.Err() != nil && a.ctx.Err() != nil { // the server is going off: it goes on from there when it is back
		return
	}
	asked := errors.Is(ctx.Err(), context.Canceled) // somebody stopped it
	var wait notYet
	switch {
	case err == nil:
		x.State, x.Error, x.Progress, x.SentAt, x.NextAt, x.Session = model.PartSent, "", 1, new(time.Now()), nil, ""
	case errors.As(err, new(unsure)):
		x.State, x.Error, x.NextAt = model.PartUnsure, i18n.Note("it_may_be_there_look", "name", PlatformNames[x.Kind]), nil
	case asked:
		x.State, x.NextAt = model.PartWaiting, nil // StopPost is waiting to take it away
	case errors.As(err, &wait):
		x.State, x.Error, x.NextAt = model.PartWaiting, i18n.Pack(wait.error), &wait.at
	case errors.As(err, new(later)) && x.Tries < len(pauses):
		x.State, x.Error, x.NextAt = model.PartWaiting, i18n.Pack(onlyText(asLater(err))), new(time.Now().Add(pauses[x.Tries]))
		x.Tries++
	default:
		x.State, x.Error, x.NextAt = model.PartError, i18n.Pack(onlyText(err)), nil
		if errors.As(err, new(shut)) {
			a.DB.Model(&model.SocialAccount{}).Where("id = ?", x.AccountID).Update("error", x.Error)
		}
	}
	save("State", "Error", "Progress", "SentAt", "NextAt", "Session", "Tries", "URL")
	if x.State == model.PartWaiting {
		return
	}
	a.dropPart(x)
	var left int64
	if a.DB.Model(&model.PostPart{}).Where("post_id = ? AND is_on AND state IN ?", p.ID, []string{model.PartWaiting, model.PartMaking, model.PartSending}).Count(&left); left == 0 {
		a.DB.Model(p).Update("state", model.PostDone)
		a.Bus.Publish(p.StationID, "posts", p.ID, false)
	}
	if x.State != model.PartSent {
		name, title, why := x.Name, p.Title, x.Error
		a.Tell(p.StationID, "podcasts", func(lang string) string {
			return i18n.T(lang, "a_post_did_not_leave", "title", title, "name", name, "why", i18n.Show(lang, why))
		})
	}
}

func asLater(err error) error {
	var l later
	errors.As(err, &l)
	return l
}

// onlyText takes away the wrapping that only says what to do with an error.
func onlyText(err error) error {
	for {
		switch e := err.(type) {
		case later:
			err = e.error
		case shut:
			err = e.error
		case unsure:
			err = e.error
		default:
			return err
		}
	}
}

// tryPart does it once.
func (a *App) tryPart(ctx context.Context, p *model.Post, x *model.PostPart, cut bool, save func(...any)) error {
	c, err := a.SocialAccount(p.StationID, x.AccountID)
	if err != nil {
		return i18n.Err("this_account_is_not_there_any_more")
	}
	if c.Error != "" {
		return i18n.Err("connect_name_again_first", "name", c.Name)
	}
	if p.At != nil && x.Tries == 0 && !cut && time.Since(*p.At) > tooLate {
		return i18n.Err("its_time_passed_while_the_server_was_off")
	}
	if cut && c.Kind == "telegram" {
		return unsure{errors.New("interrupted")}
	}
	s, err := a.Subject(p.StationID, p.About, p.Lang)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return i18n.Err("what_it_was_about_is_not_there_any_more")
	case err != nil:
		return err
	case s.Until != nil:
		return notYet{i18n.Err("it_waits_for_the_episode_to_come_out"), *s.Until}
	}
	if err := s.CheckPart(x, c); err != nil {
		return err
	}
	said := time.Time{}
	step := func(state string) func(float64) {
		x.State, x.Progress = state, 0
		save("State", "Progress")
		return func(v float64) {
			if time.Since(said) > time.Second {
				said, x.Progress = time.Now(), v
				save("Progress")
			}
		}
	}
	m, err := a.material(ctx, p, x, c, s, step)
	if err != nil {
		return err
	}
	defer m.done()
	say := step(model.PartSending)
	switch c.Kind {
	case "youtube":
		x.URL, err = a.toYouTube(ctx, c, x, m, say, save)
	case "telegram":
		x.URL, err = a.toTelegram(ctx, c, x, s, m, say)
	case "mastodon":
		x.URL, err = a.toMastodon(ctx, c, p, x, s, m, say, save)
	}
	return err
}

// ---------------------------------------------------------------- the files

// material is what is sent together with the words.
type material struct {
	file    string // video or sound
	name    string // as who receives it sees it
	mime    string
	picture []byte // JPEG
	length  float64
	w, h    int
	done    func()
}

func (a *App) postFile(x *model.PostPart) string { return a.Path("posts", utoa(x.ID)+".bin") }

func (a *App) dropPart(x *model.PostPart) { _ = os.Remove(a.postFile(x)) }

// material prepares the file: as it is when the place takes it, lighter when it weighs too much.
func (a *App) material(ctx context.Context, p *model.Post, x *model.PostPart, c *model.SocialAccount, s *Subject, step func(string) func(float64)) (*material, error) {
	m := &material{length: s.Length, done: func() {}}
	if x.With == "picture" {
		var err error
		m.picture, err = a.DrawPlacard(s.placard, p.Shape, false)
		return m, err
	}
	if err := os.MkdirAll(a.Path("posts"), 0o755); err != nil {
		return nil, err
	}
	out := a.postFile(x)
	if s.clip != nil {
		m.file, m.name, m.mime, m.w, m.h = a.ClipPath(s.clip.ID), FileName(s.Title)+".mp4", "video/mp4", 1080, 1920
		if s.clip.Shape == "wide" {
			m.w, m.h = 1920, 1080
		}
		fi, err := os.Stat(m.file)
		if err != nil {
			return nil, i18n.Err("what_it_was_about_is_not_there_any_more")
		}
		if c.Limits.Video == 0 || fi.Size() <= c.Limits.Video {
			return m, nil
		}
		err = a.prepare(ctx, out, step, func(part string, say func(float64)) error {
			return small(video.Lighter(ctx, m.file, s.Length, c.Limits.Video, part, say))
		})
		m.file = out
		return m, err
	}
	if x.With == "video" && x.Session != "" { // the rest of an upload has to be of the same file
		if _, err := os.Stat(out); err == nil {
			m.file, m.name, m.mime, m.w, m.h = out, FileName(s.Title)+".mp4", "video/mp4", 1920, 1080
			return m, nil
		}
		x.Session = ""
	}
	storage, file, _, ok := a.EpisodeFile(s.episode.Podcast, s.episode)
	if !ok {
		return nil, i18n.Err("this_episode_has_no_sound_yet")
	}
	sound, done, err := a.nearFile(storage, file)
	if err != nil {
		return nil, err
	}
	m.done = done
	if m.length == 0 { // put there before anybody measured it
		if i, err := audio.Probe(sound); err == nil {
			m.length = i.Duration
		}
	}
	fail := func(err error) (*material, error) { done(); return nil, err }
	if x.With == "video" {
		m.name, m.mime, m.w, m.h = FileName(s.Title)+".mp4", "video/mp4", 1920, 1080
		pic := a.placardSized(s.placard, 1920, 1080)
		if err := a.prepare(ctx, out, step, func(part string, say func(float64)) error { return video.Still(ctx, pic, sound, m.length, part, say) }); err != nil {
			return fail(err)
		}
		m.file = out
		return m, nil
	}
	if m.picture, err = jpegOf(a.placardSized(s.placard, 320, 320), 85); err != nil {
		return fail(err)
	}
	ext := strings.ToLower(filepath.Ext(file))
	m.file, m.name, m.mime = sound, FileName(s.Title)+ext, map[string]string{".mp3": "audio/mpeg", ".m4a": "audio/mp4"}[ext]
	if fi, err := os.Stat(sound); err != nil {
		return fail(err)
	} else if m.mime != "" && (c.Limits.Video == 0 || fi.Size() <= c.Limits.Video) {
		return m, nil
	}
	if err := a.prepare(ctx, out, step, func(part string, say func(float64)) error {
		return small(video.Sound(ctx, sound, m.length, c.Limits.Video, part, say))
	}); err != nil {
		return fail(err)
	}
	m.file, m.name, m.mime = out, FileName(s.Title)+".mp3", "audio/mpeg"
	return m, nil
}

// small says it in a way people understand when something cannot weigh that little.
func small(err error) error {
	if errors.Is(err, video.ErrTooLong) {
		return i18n.Err("too_long_for_this_place")
	}
	return err
}

func soundFits(length float64, c *model.SocialAccount) bool {
	return c.Limits.Video == 0 || video.SoundRate(length, c.Limits.Video) > 0
}

// prepare makes a file when its turn comes: one heavy thing at a time, behind what is on air.
func (a *App) prepare(ctx context.Context, out string, step func(string) func(float64), do func(part string, say func(float64)) error) error {
	say := step(model.PartMaking)
	turn := make(chan func(), 1)
	go func() { turn <- a.clips.mine() }()
	select {
	case done := <-turn:
		defer done()
	case <-ctx.Done(): // it can be a long wait: whoever stops it does not wait too
		go func() { (<-turn)() }()
		return ctx.Err()
	}
	part := out + ".part"
	defer os.Remove(part)
	if err := do(part, say); err != nil {
		return err
	}
	return os.Rename(part, out)
}

// ---------------------------------------------------------------- accounts

func (a *App) SocialAccounts(station uint) (l []model.SocialAccount, err error) {
	return l, a.DB.Where("station_id = ?", station).Order("id").Find(&l).Error
}

func (a *App) SocialAccount(station, id uint) (*model.SocialAccount, error) {
	var c model.SocialAccount
	return &c, a.DB.Where("station_id = ?", station).First(&c, id).Error
}

// CheckSocial asks a place who this key belongs to and whether it may publish there. It changes the account, and saves nothing.
func (a *App) CheckSocial(ctx context.Context, c *model.SocialAccount) error {
	ctx, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	if c.Visibility == "" {
		c.Visibility = visibilities[c.Kind][0]
	}
	if !slices.Contains(visibilities[c.Kind], c.Visibility) {
		return i18n.Err("unknown_visibility")
	}
	var err error
	switch c.Kind {
	case "youtube":
		err = a.checkYouTube(ctx, c)
	case "telegram":
		err = a.checkChannel(ctx, c)
	case "mastodon":
		err = a.checkMastodon(ctx, c)
	}
	if err == nil {
		c.Error = ""
	}
	return onlyText(err)
}

// SaveSocial keeps an account that has just been checked. What was waiting for it can leave.
func (a *App) SaveSocial(c *model.SocialAccount) error {
	a.forgetKey(c.ID)
	return a.DB.Save(c).Error
}

// DropSocial forgets an account, and tells Google that its key is not needed any more.
func (a *App) DropSocial(c *model.SocialAccount) error {
	if err := a.DB.Delete(c).Error; err != nil {
		return err
	}
	var n int64
	if c.Kind != "youtube" {
		return nil
	}
	if a.DB.Model(&model.SocialAccount{}).Where("client_id = ?", c.ClientID).Count(&n); n == 0 { // the same project may serve another station, and Google takes back everything together
		go a.revokeGoogle(c.Token)
	}
	return nil
}

// tidyPosts forgets the drafts that nobody finished, and the files left behind.
func (a *App) tidyPosts() {
	a.DB.Where("state = ? AND created_at < ?", model.PostDraft, time.Now().AddDate(0, 0, -60)).Delete(&model.Post{})
	l, _ := os.ReadDir(a.Path("posts"))
	for _, f := range l {
		if i, err := f.Info(); err == nil && time.Since(i.ModTime()) > 7*24*time.Hour {
			_ = os.Remove(a.Path("posts", f.Name()))
		}
	}
}

// webAt makes an address out of what people type: "social.example" is one too.
func webAt(s string) (string, error) {
	if s = strings.TrimSpace(s); !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", i18n.Err("invalid_address")
	}
	return u.Scheme + "://" + u.Host, nil
}
