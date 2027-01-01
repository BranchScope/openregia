package core

import (
	"context"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// The page of a sponsor. What they send waits here for a yes: it is not in the music, and nothing that plays knows about it.

const (
	AdBytes   = 60 << 20
	AdMost    = 5 * time.Minute
	AdLeast   = 2 * time.Second
	AdWaiting = 10 // of one sponsor
	AdKept    = 180 * 24 * time.Hour
	adDraft   = 24 * time.Hour // uploaded and never sent
	adSilence = -50.0          // dBFS: below this nobody hears anything
)

// AskPath is the recording of a request, while it waits. It is always a copy made here, never the file that arrived.
func (a *App) AskPath(id uint) string { return a.Path("sponsors", utoa(id)+".mp3") }

// SponsorDoor is the page of a sponsor, or a new one that is still closed.
func (a *App) SponsorDoor(c *model.Campaign) *model.SponsorDoor {
	d := model.SponsorDoor{CampaignID: c.ID, StationID: c.StationID}
	if a.DB.Where("campaign_id = ?", c.ID).Limit(1).Find(&d).RowsAffected == 0 {
		d.Mail = a.MonthSponsor(c).Mail
	}
	return &d
}

// OpenSponsorDoor gives the page a new address. The one before stops working.
func (a *App) OpenSponsorDoor(d *model.SponsorDoor, on bool) error {
	if d.Key, d.Hash, d.SeenAt = "", "", nil; on {
		d.Key = Token(18)
		d.Hash = HashToken(d.Key)
	}
	a.DropAdParts(d.CampaignID, 0)
	return a.DB.Omit("Campaign").Save(d).Error
}

// DoorOf finds whose page an address is.
func (a *App) DoorOf(station uint, key string) *model.SponsorDoor {
	var d model.SponsorDoor
	if key == "" || a.DB.Preload("Campaign").Where("station_id = ? AND hash = ?", station, HashToken(key)).Limit(1).Find(&d).RowsAffected == 0 || d.Campaign == nil {
		return nil
	}
	return &d
}

// DoorURL is the address of the page, or "" when it is closed.
func (e *Engine) DoorURL(d *model.SponsorDoor) string {
	if d.Key == "" {
		return ""
	}
	return e.app.URL("/" + e.st.Load().ShortName + "/sponsor/" + d.Key)
}

// AdPart is how the pieces of a sponsor's file are called until they are all here.
func AdPart(campaign uint) string { return "sponsor" + utoa(campaign) }

// DropAdParts deletes the files that did not arrive whole, except the newest ones. Those nobody finishes go after a day, with those
// of the music: see cleanup.
func (a *App) DropAdParts(campaign uint, leave int) {
	l, _ := filepath.Glob(a.Path("uploads", AdPart(campaign)+"-*"))
	at := func(p string) (t time.Time) {
		if fi, err := os.Stat(p); err == nil {
			t = fi.ModTime()
		}
		return t
	}
	slices.SortFunc(l, func(x, y string) int { return at(y).Compare(at(x)) })
	for _, p := range l[min(leave, len(l)):] {
		_ = os.Remove(p)
	}
}

var readingAd sync.Mutex // one at a time: whoever sends them is not the one who pays for the processor

// TakeAd checks what a sponsor sent and makes our own copy of it.
func (a *App) TakeAd(x *model.SponsorAsk, tmp string) error {
	readingAd.Lock()
	defer readingAd.Unlock()
	if i, err := audio.Probe(tmp); err != nil {
		return i18n.Err("the_recording_cant_be_read")
	} else if i.Duration > AdMost.Seconds()+1 {
		return i18n.Err("a_recording_lasts_n_minutes_at_most", "n", int(AdMost.Minutes()))
	}
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	l, err := audio.Loud(ctx, tmp) // what a file says about itself is not always true: this one reads it all
	if err != nil {
		return i18n.Err("the_recording_cant_be_read")
	}
	if x.Length, err = checkAd(l); err != nil {
		return err
	}
	if err := os.MkdirAll(a.Path("sponsors"), 0o755); err != nil {
		return err
	}
	out := a.Path("tmp", Token(8)+".mp3")
	defer os.Remove(out)
	if err := audio.Convert(tmp, out, "mp3", 256, "-map_metadata", "-1"); err != nil { // what the file says of who made it stays out
		return i18n.Err("the_recording_cant_be_read")
	}
	if err := a.DB.Omit("Campaign").Create(x).Error; err != nil {
		return err
	}
	if err := os.Rename(out, a.AskPath(x.ID)); err != nil {
		a.DB.Delete(x)
		return err
	}
	return nil
}

// checkAd tells how long a recording is, if it can go on air.
func checkAd(l []float32) (float64, error) {
	length := math.Round(float64(len(l))/audio.Loudness*10) / 10
	top := float32(0)
	for _, v := range l {
		top = max(top, v)
	}
	switch {
	case length > AdMost.Seconds()+1:
		return 0, i18n.Err("a_recording_lasts_n_minutes_at_most", "n", int(AdMost.Minutes()))
	case length < AdLeast.Seconds():
		return 0, i18n.Err("the_recording_is_too_short")
	case 20*math.Log10(float64(top)/32768+1e-9) < adSilence:
		return 0, i18n.Err("there_is_no_sound_in_the_recording")
	}
	return length, nil
}

// DropAsk takes a request away with its recording.
func (a *App) DropAsk(x *model.SponsorAsk) error {
	_ = os.Remove(a.AskPath(x.ID))
	return a.DB.Delete(x).Error
}

// DropAsks does it with many of them. What is asked goes away with who asked: nothing of it is kept in the bin.
func (a *App) DropAsks(where string, args ...any) {
	var l []model.SponsorAsk
	a.DB.Where(where, args...).Find(&l)
	for i := range l {
		if err := a.DropAsk(&l[i]); err != nil {
			slog.Warn("what a sponsor sent could not be deleted", "ask", l[i].ID, "error", err)
		}
	}
}

// tendAsks deletes what was never sent, and the answers of long ago.
func (a *App) tendAsks() {
	now := time.Now()
	a.DropAsks("state = 'draft' AND created_at < ? OR answered_at < ?", now.Add(-adDraft), now.Add(-AdKept))
}

// KeepAd puts a recording that got its yes among the music, in the folder of the sponsors.
func (a *App) KeepAd(x *model.SponsorAsk, c *model.Campaign, store storage.Driver, lang string) (*model.Media, error) {
	st := a.Engine(x.StationID).Station()
	dst, err := FreeName(store, storage.Clean(path.Join(SafeName(i18n.T(lang, "sponsors")), SafeName(c.Name+" "+x.Name)+".mp3")))
	if err != nil {
		return nil, err
	}
	tmp := a.Path("tmp", Token(8)+".mp3") // a copy: if something goes wrong the request is still whole
	defer os.Remove(tmp)
	b, err := os.ReadFile(a.AskPath(x.ID))
	if err != nil {
		return nil, i18n.Err("the_recording_is_gone")
	}
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return nil, err
	}
	m, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
	if err != nil {
		return nil, err
	}
	m.Title, m.Artist = x.Name, c.Name
	m.Artists, m.SongID = []string{m.Artist}, SongID(m.Artist, m.Title)
	_ = a.SaveTags(m, false)
	return m, a.DB.Model(m).Select("title", "artist", "artists", "song_id").Updates(m).Error
}

// TellSponsor sends the answer, when there is an address to send it to. It is on their page anyway.
func (a *App) TellSponsor(d *model.SponsorDoor, x *model.SponsorAsk) {
	if d.Mail == "" || d.Key == "" || !a.MailReady() {
		return
	}
	e, lang := a.Engine(d.StationID), d.Locale
	if lang == "" {
		lang = a.Settings().Locale
	}
	what := i18n.T(lang, "the_days_and_hours_you_asked_for")
	if x.Plan == nil {
		what = i18n.T(lang, "the_recording_name", "name", x.Name)
	}
	title := i18n.Key("station_said_yes")
	if x.State == "no" {
		title = i18n.Key("station_said_no")
	}
	lines := []string{what}
	if s := strings.TrimSpace(x.Answer); s != "" {
		lines = append(lines, s)
	}
	go func() {
		defer caught("sponsor")
		name := e.Station().Name
		if err := e.mailMonth(d.Mail, lang, i18n.T(lang, title, "station", name), lines, i18n.T(lang, "open_your_page"), e.DoorURL(d), i18n.T(lang, "why_this_mail_answer", "station", name)); err != nil {
			slog.Warn("the answer to a sponsor did not leave", "sponsor", d.CampaignID, "error", err)
		}
	}()
}
