package core

import (
	"cmp"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The team's board. Everybody sees what is written there, and who has to act also gets a message: on Telegram if they connected it,
// or else by email.

const (
	BoardOpen = 500 // things that are not done, in a station
	boardHour = 9   // of the day something is due: when who has to do it is reminded
)

// BoardPerson is somebody who can be asked to do something.
type BoardPerson struct {
	DJ   bool   `json:"dj"` // without an account
	ID   uint   `json:"id"`
	Name string `json:"name"`
	By   string `json:"by"` // how a message reaches them: telegram, email or nothing
}

// Called is the name of a person. Who has none is called like the first half of their address: the rest is nobody's business.
func Called(u *model.User) string {
	name, _, _ := strings.Cut(u.Email, "@")
	return cmp.Or(u.Name, name)
}

// ofAccount tells which account goes live from the browser with this DJ. 0: they are a DJ of their own.
func ofAccount(d *model.Streamer) uint {
	id, ok := strings.CutPrefix(d.Username, "studio-")
	n, err := strconv.ParseUint(id, 10, 64)
	if !ok || err != nil {
		return 0
	}
	return uint(n)
}

// BoardPeople are those who work on a station, by name.
func (a *App) BoardPeople(station uint) []BoardPerson {
	var us []model.User
	var ds []model.Streamer
	var with, djs []uint
	a.DB.Preload("Roles.Permissions").Find(&us)
	a.DB.Where("station_id = ? AND is_active", station).Find(&ds)
	if a.TelegramBot().Token != "" {
		a.DB.Model(&model.TelegramChat{}).Where("alerts").Pluck("user_id", &with)
		a.DB.Model(&model.DJChat{}).Where("station_id = ?", station).Pluck("streamer_id", &djs)
	}
	out, mail := []BoardPerson{}, a.MailReady()
	for i := range us {
		if u := &us[i]; CanStation(u, station, "view") {
			p := BoardPerson{ID: u.ID, Name: Called(u)}
			if slices.Contains(with, u.ID) {
				p.By = "telegram"
			} else if mail {
				p.By = "email"
			}
			out = append(out, p)
		}
	}
	for i := range ds {
		if d := &ds[i]; ofAccount(d) == 0 {
			p := BoardPerson{DJ: true, ID: d.ID, Name: djName(d)}
			if slices.Contains(djs, d.ID) {
				p.By = "telegram"
			}
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(x, y BoardPerson) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out
}

// TellBoard writes to who has to act. For the next shift it is who goes on air next, when somebody has shifts, and never who wrote
// it: byDJ says which DJ without an account did.
func (a *App) TellBoard(x *model.BoardItem, byDJ uint) {
	station := a.Engine(x.StationID).Station().Name
	head := func(lang string) string {
		id := i18n.Key("name_gives_you_something_to_do")
		if x.Kind == "shift" {
			id = i18n.Key("name_hands_over_to_you")
		}
		return i18n.T(lang, id, "name", x.ByName, "station", station)
	}
	user, dj := x.UserID, x.StreamerID
	if x.Kind == "shift" && user == nil && dj == nil {
		now := time.Now()
		var own []uint
		a.DB.Model(&model.Streamer{}).Where("station_id = ? AND (id = ? OR username = ?)", x.StationID, byDJ, "studio-"+utoa(x.ByID)).Pluck("id", &own)
		t := nextTurn(a.Turns(x.StationID, 0, now, now.AddDate(0, 0, 14)), now, own)
		if t == nil {
			return
		}
		dj = &t.DJ
	}
	if dj != nil {
		var d model.Streamer
		if a.DB.First(&d, *dj).Error != nil {
			return
		}
		if u := ofAccount(&d); u != 0 {
			user, dj = &u, nil
		}
	}
	switch {
	case user != nil && *user != x.ByID:
		a.boardToUser(x, *user, head)
	case dj != nil:
		a.boardToDJ(x, *dj, head)
	}
}

// nextTurn is the one that begins after now: who is at work is handing over. Those of who writes do not count.
func nextTurn(l []Turn, now time.Time, own []uint) *Turn {
	if i := slices.IndexFunc(l, func(t Turn) bool { return t.Start.After(now) && !slices.Contains(own, t.DJ) }); i >= 0 {
		return &l[i]
	}
	return nil
}

func (a *App) boardToUser(x *model.BoardItem, id uint, head func(lang string) string) {
	u, err := a.UserByID(id)
	if err != nil {
		return
	}
	text := a.boardText(x, "/station/"+a.Engine(x.StationID).Station().UUID+"/board")
	a.TellDevices(TeamNews{Station: x.StationID, Kind: "team", User: id, Text: func(lang string) string { return "📌 " + head(lang) + "\n\n" + text(lang) }})
	var l []model.TelegramChat
	if a.TelegramBot().Token != "" {
		a.DB.Where("user_id = ? AND alerts", id).Find(&l)
	}
	if len(l) > 0 {
		who := make([]chat, len(l))
		for i, c := range l {
			who[i] = chat{c, cmp.Or(u.Locale, c.Locale)}
		}
		go a.tellAll(who, func(lang string) string { return "📌 " + head(lang) + "\n\n" + text(lang) })
	} else if a.MailReady() {
		lang := cmp.Or(u.Locale, a.Settings().Locale)
		go func() {
			defer caught("board")
			if err := a.SendMail([]string{u.Email}, head(lang), text(lang)); err != nil {
				slog.Warn("a message of the board did not leave", "user", id, "error", err)
			}
		}()
	}
}

func (a *App) boardToDJ(x *model.BoardItem, id uint, head func(lang string) string) {
	var l []model.DJChat
	a.DB.Where("streamer_id = ?", id).Find(&l)
	text := a.boardText(x, "/"+a.Engine(x.StationID).Station().ShortName+"/dj")
	for i := range l {
		c := l[i]
		go a.tellDJ(&c, "📌 "+head(c.Locale)+"\n\n"+text(c.Locale))
	}
}

// boardText is what was written, with the day, what it is about and where to see it.
func (a *App) boardText(x *model.BoardItem, page string) func(lang string) string {
	about := ""
	if x.MediaID != nil {
		var m model.Media
		if a.DB.Select("title", "artist", "path").First(&m, *x.MediaID).Error == nil {
			about = "\n🎵 " + strings.TrimPrefix(m.Artist+" – "+cmp.Or(m.Title, m.Path), " – ")
		}
	} else if x.EpisodeID != nil {
		var e model.Episode
		if a.DB.Select("title").First(&e, *x.EpisodeID).Error == nil {
			about = "\n🎙 " + e.Title
		}
	}
	if page = a.URL(page); page[0] == '/' { // nobody said yet where this station is
		page = ""
	}
	return func(lang string) string {
		s := x.Text + about
		if day, err := time.Parse(time.DateOnly, x.Day); err == nil {
			s += "\n📅 " + i18n.T(lang, "by_day", "day", monthName(lang, day.Format(monthForm), day.Day()))
		}
		return strings.TrimSpace(s + "\n\n" + page)
	}
}

// boardDue tells whether it is time to remind somebody: in the morning of that day, or later if the server was off.
func boardDue(x *model.BoardItem, now time.Time) bool {
	today := now.Format(time.DateOnly)
	return x.Day != "" && x.DoneAt == nil && x.Reminded < x.Day && (x.Day < today || x.Day == today && now.Hour() >= boardHour)
}

// remindBoard runs every ten minutes.
func (a *App) remindBoard() {
	var l []model.BoardItem
	a.DB.Where("done_at IS NULL AND day <> '' AND reminded < day AND day <= ? AND (user_id IS NOT NULL OR streamer_id IS NOT NULL)", time.Now().Add(14*time.Hour).UTC().Format(time.DateOnly)).Order("id").Limit(200).Find(&l)
	for i := range l {
		x := &l[i]
		e := a.Engine(x.StationID)
		if !boardDue(x, time.Now().In(e.Loc())) {
			continue
		}
		a.DB.Model(x).Update("reminded", x.Day)
		head := func(lang string) string {
			return i18n.T(lang, "you_have_something_to_do_today", "station", e.Station().Name)
		}
		if x.UserID != nil {
			a.boardToUser(x, *x.UserID, head)
		} else {
			a.boardToDJ(x, *x.StreamerID, head)
		}
	}
}
