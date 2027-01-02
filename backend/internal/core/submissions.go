package core

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// The mail from the artists. A track from somebody nobody knows is looked at before anything else, and what stays is a copy written
// here. It waits outside of the music: only a yes puts it there.

const (
	SubmitMB      = 150 // the largest file, when the station did not choose
	SubmitMostMB  = 500
	SubmitLongest = 20 * time.Minute
	submitLeast   = 10 * time.Second
	SubmitWaiting = 200
	submitRoom    = 2 << 30 // for each station, with what is still arriving
	submitQueue   = 6       // files that are waiting to be looked at
	submitHalf    = time.Hour
	submitDraft   = 3 * time.Hour
	SubmitHeard   = 7 * 24 * time.Hour   // the sound, after the answer
	SubmitKept    = 180 * 24 * time.Hour // the rest
	submitMail    = 2 * time.Minute      // an answer pressed by mistake can still be put back
)

// SubmitTerms is the statement about the rights that who sends a track accepts.
type SubmitTerms struct {
	Text string `json:"text"`
	Read string `json:"read"` // what comes back with the yes: the text can change while somebody reads it
}

// UsualSubmitTerms is the statement of who did not write their own.
func UsualSubmitTerms(lang, station string) string {
	return i18n.T(lang, "artist_terms", "station", station)
}

// TermsToSubmit are in the language of who reads, with the same choice as for the guests: see ConsentTerms.
func TermsToSubmit(st *model.Station, lang string) SubmitTerms {
	s := ""
	for _, v := range []string{st.Submit.Terms[lang], st.Submit.Terms["en"], UsualSubmitTerms(lang, st.Name)} {
		if s = strings.TrimSpace(strings.ReplaceAll(v, "{station}", st.Name)); s != "" {
			break
		}
	}
	return SubmitTerms{s, HashToken(lang + "\n" + s)[:24]}
}

// SubmitBytes is the largest file a station takes.
func SubmitBytes(st *model.Station) int64 { return int64(cmp.Or(st.Submit.MostMB, SubmitMB)) << 20 }

func (a *App) submitPath(x *model.Submission, ext string) string {
	return a.Path("submissions", utoa(x.StationID), utoa(x.ID)+ext)
}

// SubmissionFile is the sound of a track: ours, whole, or the light one for who listens in the panel. Empty: it is not there any more.
func (a *App) SubmissionFile(x *model.Submission, light bool) string {
	l := []string{".flac", ".mp3"}
	if light {
		l = []string{".light.mp3", ".mp3"}
	}
	for _, ext := range l {
		if p := a.submitPath(x, ext); isFile(p) {
			return p
		}
	}
	return ""
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// SubmitPart is how the pieces of a file are called until they are all here. who is the hash of their network.
func SubmitPart(station uint, who string) string {
	return "artist" + utoa(station) + "." + who[:min(16, len(who))]
}

var (
	reading   sync.Map // the files being looked at, or in line for it. After a restart nobody is looking at them any more
	readingIn atomic.Int32
	readOne   sync.Mutex // one at a time: whoever sends them is not the one who pays for the processor
)

// MayReceive says whether one more file can begin to arrive.
func (a *App) MayReceive(st *model.Station, who string) error {
	if readingIn.Load() >= submitQueue {
		return i18n.Err("many_tracks_are_arriving_try_later")
	}
	halves, _ := filepath.Glob(a.Path("uploads", "artist"+utoa(st.ID)+".*"))
	arriving, theirs := int64(1), 0
	for _, p := range halves {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		mine, still := strings.HasPrefix(filepath.Base(p), SubmitPart(st.ID, who)+"-"), time.Since(fi.ModTime())
		if still > submitHalf || mine && still > 2*time.Minute { // whoever begins again does not go on with the one before
			_ = os.Remove(p)
			continue
		}
		if arriving++; mine {
			theirs++
		}
	}
	if theirs >= 3 { // the same address may be of a whole school
		return i18n.Err("many_tracks_are_arriving_try_later")
	}
	var n struct{ Waiting, Size int64 }
	a.DB.Raw("SELECT count(*) FILTER (WHERE state IN ('checking', 'draft', 'waiting')) AS waiting, coalesce(sum(size), 0) AS size FROM submissions WHERE station_id = ?", st.ID).Scan(&n)
	if n.Waiting >= SubmitWaiting || n.Size+arriving*SubmitBytes(st) > max(submitRoom, 2*SubmitBytes(st)) {
		return i18n.Err("too_many_tracks_are_waiting")
	}
	return nil
}

// TakeSubmission takes a file that is here whole and has it looked at. code is for who sent it: it is not kept, only its hash is.
func (a *App) TakeSubmission(st *model.Station, who, lang, tmp string) (x *model.Submission, code string, err error) {
	fi, err := os.Stat(tmp)
	if err != nil {
		return nil, "", err
	}
	code = Token(18)
	x = &model.Submission{StationID: st.ID, State: "checking", CreatedAt: time.Now(), IPHash: who, Code: HashToken(code), Locale: lang, Size: fi.Size()}
	if err := os.MkdirAll(a.Path("submissions", utoa(st.ID)), 0o755); err != nil {
		return nil, "", err
	}
	if err := a.DB.Create(x).Error; err != nil {
		return nil, "", err
	}
	if err := os.Rename(tmp, a.submitPath(x, ".in")); err != nil {
		a.DB.Delete(x)
		return nil, "", err
	}
	reading.Store(x.ID, true)
	readingIn.Add(1)
	go func() {
		defer caught("submissions")
		defer func() { reading.Delete(x.ID); readingIn.Add(-1) }()
		a.readSubmission(*x)
	}()
	return x, code, nil
}

func (a *App) readSubmission(x model.Submission) {
	readOne.Lock()
	defer readOne.Unlock()
	in := a.submitPath(&x, ".in")
	defer os.Remove(in)
	ctx, cancel := context.WithTimeout(a.ctx, audio.ReceiveWait)
	defer cancel()
	s, err := audio.Receive(ctx, in, a.submitPath(&x, ""), SubmitLongest.Seconds())
	if err == nil {
		x.Kind, x.Kbps, x.Rate, x.Bits, x.Length = s.Kind, s.Kbps, s.Rate, s.Bits, s.Length
		err = a.weigh(&x)
	}
	x.State = "draft"
	if err != nil {
		a.dropSound(&x)
		x.State, x.Problem, x.Size = "bad", i18n.Pack(err), 0
	}
	// They may have taken it back in the meantime.
	if a.DB.Model(&x).Where("state = 'checking'").Select("State", "Problem", "Kind", "Kbps", "Rate", "Bits", "Length", "Size", "Sum").Updates(&x).RowsAffected == 0 {
		a.dropSound(&x)
	}
}

// weigh looks at what came out: how long it is, how much room it takes, and whether it is here already.
func (a *App) weigh(x *model.Submission) error {
	switch {
	case x.Length > SubmitLongest.Seconds()+0.5:
		return i18n.Err("a_track_lasts_n_minutes_at_most", "n", int(SubmitLongest.Minutes()))
	case x.Length < submitLeast.Seconds():
		return i18n.Err("a_track_lasts_n_seconds_at_least", "n", int(submitLeast.Seconds()))
	}
	p := a.SubmissionFile(x, false)
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New() // of our copy: the same track with other tags is still the same
	if x.Size, err = io.Copy(h, f); err != nil {
		return err
	}
	if fi, err := os.Stat(a.submitPath(x, ".light.mp3")); err == nil {
		x.Size += fi.Size()
	}
	x.Sum = hex.EncodeToString(h.Sum(nil))
	var again int64
	if a.DB.Model(&model.Submission{}).Where("station_id = ? AND sum = ? AND id <> ? AND state IN ('waiting', 'yes', 'no')", x.StationID, x.Sum, x.ID).Count(&again); again > 0 {
		return i18n.Err("this_track_was_sent_already")
	}
	return nil
}

// dropSound deletes what there is to hear of a track.
func (a *App) dropSound(x *model.Submission) {
	for _, ext := range []string{".flac", ".mp3", ".light.mp3", ".in"} {
		_ = os.Remove(a.submitPath(x, ext))
	}
}

// SubmissionsOf gives back their tracks to who has the codes.
func (a *App) SubmissionsOf(station uint, codes []string) []model.Submission {
	l := []model.Submission{}
	h := []string{}
	for _, c := range codes[:min(len(codes), 30)] {
		h = append(h, HashToken(c))
	}
	if len(h) == 0 {
		return l
	}
	a.DB.Where("station_id = ? AND code IN ?", station, h).Order("id DESC").Find(&l)
	for i := range l {
		if _, on := reading.Load(l[i].ID); l[i].State == "checking" && !on { // the program stopped meanwhile
			l[i].State, l[i].Problem = "bad", i18n.Pack(i18n.Err("send_the_track_again"))
		}
	}
	return l
}

// SubmitForm is what goes with a track.
type SubmitForm struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Owner  string `json:"owner"`
	Email  string `json:"email"`
	ISRC   string `json:"isrc"`
	Link   string `json:"link"`
	Note   string `json:"note"`
	Agree  bool   `json:"agree"`
	Read   string `json:"read"`
}

// plainLine is a line of text written by somebody nobody knows: also without the marks that turn the direction of what follows.
func plainLine(s string, most int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, OneLine(s))), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

// Blocked tells whether the station wants nothing more from there.
func (a *App) Blocked(station uint, who, email string) (is bool) {
	a.DB.Raw("SELECT EXISTS (SELECT 1 FROM submissions WHERE station_id = ? AND blocked AND (ip_hash = ? OR email <> '' AND email = ?))", station, who, email).Scan(&is)
	return is
}

// SendSubmission puts a track in front of the station. The email is checked by who calls.
func (a *App) SendSubmission(st *model.Station, x *model.Submission, in *SubmitForm, lang string) error {
	t := TermsToSubmit(st, lang)
	x.Title, x.Artist, x.Owner, x.Email = plainLine(in.Title, 150), plainLine(in.Artist, 150), plainLine(in.Owner, 200), in.Email
	x.ISRC = CleanISRC(in.ISRC)
	x.Link = plainLine(in.Link, 300)
	x.Note = Clip(strings.TrimSpace(Clean(in.Note)), 2000)
	switch {
	case x.Title == "" || x.Artist == "" || x.Owner == "":
		return i18n.Err("write_title_artist_and_who_owns_the_rights")
	case in.ISRC != "" && x.ISRC == "":
		return i18n.Err("an_isrc_is_twelve_letters_and_digits")
	case x.Link != "" && !strings.HasPrefix(x.Link, "https://") && !strings.HasPrefix(x.Link, "http://"):
		return i18n.Err("a_link_begins_with_https")
	case !in.Agree:
		return i18n.Err("first_accept_the_statement")
	case in.Read != t.Read:
		return i18n.Err("the_text_has_changed_read_it_again")
	case a.Blocked(st.ID, x.IPHash, x.Email):
		return i18n.Err("this_station_takes_no_more_tracks_from_you")
	}
	now := time.Now()
	x.State, x.SentAt, x.Terms, x.Locale = "waiting", &now, t.Text, lang
	r := a.DB.Model(x).Where("state = 'draft'").Select("State", "SentAt", "Title", "Artist", "Owner", "Email", "ISRC", "Link", "Note", "Terms", "Locale").Updates(x)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return i18n.Err("send_the_track_again")
	}
	a.Bus.Publish(st.ID, "submissions", map[string]bool{}, false)
	var others int64
	a.DB.Model(&model.Submission{}).Where("station_id = ? AND id <> ? AND sent_at > ?", st.ID, x.ID, now.Add(-time.Hour)).Count(&others)
	if others == 0 { // one message an hour, however many they are
		title, from, url := x.Title, x.Artist, a.URL("/station/"+st.UUID+"/artists")
		a.Tell(st.ID, "media", func(lang string) string {
			return "🎸 " + i18n.T(lang, "name_sent_the_track_title", "name", from, "title", title) + "\n\n" + url
		})
	}
	return nil
}

// CleanISRC takes the code of a recording as people write it. Empty: it is not one.
func CleanISRC(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", ".", "").Replace(strings.TrimSpace(s)))
	s = strings.TrimPrefix(s, "ISRC")
	if len(s) != 12 {
		return ""
	}
	for i, r := range s {
		letter, digit := r >= 'A' && r <= 'Z', r >= '0' && r <= '9'
		if i < 2 && !letter || i >= 2 && i < 5 && !letter && !digit || i >= 5 && !digit {
			return ""
		}
	}
	return s
}

// copyWhole copies a large file without reading it all in memory, unlike copyFile.
func copyWhole(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// KeepSubmission puts a track that got its yes among the music, in the folder of the artists.
func (a *App) KeepSubmission(x *model.Submission, st *model.Station, store storage.Driver, lang string) (*model.Media, error) {
	src := a.SubmissionFile(x, false)
	if src == "" {
		return nil, i18n.Err("the_track_is_gone")
	}
	ext := path.Ext(src)
	dst, err := FreeName(store, storage.Clean(path.Join(SafeName(i18n.T(lang, "from_the_artists")), SafeName(x.Artist+" - "+x.Title)+ext)))
	if err != nil {
		return nil, err
	}
	tmp := a.Path("tmp", Token(8)+ext) // a copy: the track can be heard for some days more, and the yes can be put back
	defer os.Remove(tmp)
	if err := copyWhole(src, tmp); err != nil {
		return nil, err
	}
	m, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
	if err != nil {
		return nil, err
	}
	m.Title, m.Artist, m.ISRC = x.Title, x.Artist, x.ISRC
	CleanCredit(m)
	m.Artists = SplitArtists(m.Artist)
	m.SongID = SongID(m.Artist, m.Title)
	_ = a.SaveTags(m, false)
	return m, a.DB.Model(m).Select("title", "artist", "artists", "song_id", "isrc").Updates(m).Error
}

// DropSubmissions deletes some tracks with their sound. Within a change, both can be put back.
func (a *App) DropSubmissions(where string, args ...any) (int64, error) {
	var l []model.Submission
	if err := a.DB.Where(where, args...).Find(&l).Error; err != nil {
		return 0, err
	}
	for i := range l {
		if err := a.DB.Delete(&l[i]).Error; err != nil {
			return int64(i), err
		}
		for _, ext := range []string{".flac", ".mp3", ".light.mp3"} {
			a.discardLocal(a.submitPath(&l[i], ext))
		}
		_ = os.Remove(a.submitPath(&l[i], ".in"))
	}
	return int64(len(l)), nil
}

// AnsweredSubmission sends the answer in a while, when the station wants it to go by email.
func (a *App) AnsweredSubmission(st *model.Station, x *model.Submission) {
	if st.Submit.Quiet || x.Email == "" || !a.MailReady() {
		return
	}
	id, base := x.ID, a.Engine(st.ID).app // not the one of this change, which is over by then
	time.AfterFunc(submitMail, func() {
		defer caught("submissions")
		base.mailSubmissions("id = ?", id)
	})
}

// mailSubmissions writes to who got an answer. What is put back before it leaves is not answered any more.
func (a *App) mailSubmissions(where string, args ...any) {
	if a.ctx.Err() != nil || !a.MailReady() {
		return
	}
	var l []model.Submission
	now := time.Now()
	a.DB.Where("state IN ('yes', 'no') AND mailed_at IS NULL AND email <> '' AND answered_at BETWEEN ? AND ?", now.Add(-24*time.Hour), now.Add(5*time.Second-submitMail)).Where(where, args...).Find(&l)
	for i := range l {
		x := &l[i]
		st := a.Engine(x.StationID).Station()
		if st.ID == 0 || st.Submit.Quiet {
			continue
		}
		// Taken before it is written: two at the same time would send two.
		if a.DB.Model(x).Where("mailed_at IS NULL AND state = ?", x.State).Update("mailed_at", now).RowsAffected == 0 {
			continue
		}
		title := i18n.Key("station_said_yes")
		if x.State == "no" {
			title = i18n.Key("station_said_no")
		}
		lines := []string{x.Artist + " - " + x.Title}
		if x.Answer != "" {
			lines = append(lines, strings.Split(x.Answer, "\n")...)
		}
		page := ""
		if st.EnablePublicPage {
			page = a.URL("/" + st.ShortName)
		}
		if err := a.Engine(st.ID).mailMonth(x.Email, x.Locale, i18n.T(x.Locale, title, "station", st.Name), lines, i18n.T(x.Locale, "open_the_page_of_the_station"), page, i18n.T(x.Locale, "why_this_mail_track", "station", st.Name)); err != nil {
			slog.Warn("the answer to an artist did not leave", "submission", x.ID, "error", err)
			a.DB.Model(x).Update("mailed_at", nil) // with the next round
		}
	}
}

// tendSubmissions deletes what was never sent, the sound of what got its answer, and after half a year the rest. Who is blocked stays.
func (a *App) tendSubmissions() {
	now := time.Now()
	_, err := a.DropSubmissions("state IN ('checking', 'bad', 'draft') AND created_at < ? OR state IN ('yes', 'no') AND NOT blocked AND answered_at < ?", now.Add(-submitDraft), now.Add(-SubmitKept))
	if err != nil {
		slog.Warn("old tracks of the artists were not deleted", "error", err)
	}
	var l []model.Submission
	a.DB.Where("state IN ('yes', 'no') AND size > 0 AND answered_at < ?", now.Add(-SubmitHeard)).Find(&l)
	for i := range l {
		a.dropSound(&l[i])
		a.DB.Model(&l[i]).Update("size", 0)
	}
	a.mailSubmissions("true")
}

// SaveSubmit keeps what the station chose for the page of the artists.
func (a *App) SaveSubmit(st *model.Station, in model.SubmitConfig) error {
	in.Words = Clip(strings.TrimSpace(Clean(in.Words)), 2000)
	terms := map[string]string{}
	for lang, s := range in.Terms {
		if s = Clip(strings.TrimSpace(Clean(s)), 4000); s != "" && i18n.Match(lang) == lang {
			terms[lang] = s
		}
	}
	in.Terms = terms
	if in.MostMB < 0 || in.MostMB > SubmitMostMB {
		return i18n.Err("a_track_can_be_n_mb_at_most", "n", SubmitMostMB)
	}
	if err := a.DB.Model(&model.Station{ID: st.ID}).Select("Submit").Updates(&model.Station{Submit: in}).Error; err != nil {
		return err
	}
	st.Submit = in
	a.Engine(st.ID).Reload()
	return nil
}

// WaitingSubmissions counts the tracks without an answer.
func (a *App) WaitingSubmissions(station uint) int {
	var n int64
	a.DB.Model(&model.Submission{}).Where("station_id = ? AND state = 'waiting'", station).Count(&n)
	return int(n)
}
