package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The remote control on Telegram: buttons in the private chat with a bot. Every button goes through the same requests
// the control panel makes, in the name of the person: permissions, checks and the log of the changes stay the same.

type asUser struct{} // context key: who a request made from here belongs to

type remote struct {
	mu    sync.Mutex
	codes map[string]invite // links that connect a chat, used once
	djs   map[string]invite // the same for the reminders of a DJ
	voice map[int64]string  // the last recording received in each chat

	turn sync.Mutex       // one at a time: who presses a button, and who keeps the menus up to date
	last map[int64]string // the menu that each chat sees
}

type invite struct {
	user  uint
	until time.Time
}

func (s *Server) remoteRoutes() {
	s.handle("GET", "/api/me/telegram", "user", "your_remote_control", myTelegram)
	s.handle("POST", "/api/me/telegram", "user", "connect_a_telegram_chat", s.connectTelegram)
	s.handle("DELETE", "/api/me/telegram/{id}", "user", "disconnect_a_telegram_chat", disconnectTelegram)
	s.handle("PUT", "/api/system/telegram", "super", "choose_the_bot_of_the_remote_control", chooseBot)
	go s.listenTelegram()
	go s.followOnAir()
}

func myTelegram(c *Ctx) error {
	chats := []model.TelegramChat{}
	c.DB.Where("user_id = ?", c.User.ID).Order("id").Find(&chats)
	b := c.App.TelegramBot()
	return c.JSON(map[string]any{"bot": b.Name, "chats": chats, "can_choose": core.IsSuper(c.User)})
}

func (s *Server) connectTelegram(c *Ctx) error {
	b := c.App.TelegramBot()
	if b.Token == "" {
		return bad("the_remote_control_is_off")
	}
	code := core.Token(18)
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	if s.remote.codes == nil {
		s.remote.codes = map[string]invite{}
	}
	for k, v := range s.remote.codes {
		if time.Now().After(v.until) || v.user == c.User.ID {
			delete(s.remote.codes, k)
		}
	}
	s.remote.codes[code] = invite{c.User.ID, time.Now().Add(15 * time.Minute)}
	return c.JSON(map[string]string{"url": "https://t.me/" + b.Name + "?start=" + code})
}

func disconnectTelegram(c *Ctx) error {
	c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.ID("id")).Delete(&model.TelegramChat{})
	return c.OK()
}

func chooseBot(c *Ctx) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.SetTelegramBot(in.Token); err != nil {
		return err
	}
	c.Audit("update", "system", "", i18n.Note("remote_control_on_telegram"), nil)
	return c.OK()
}

const (
	menuFollows = 12 * time.Hour   // after the last time they touched it: a menu nobody looks at is left alone
	menuPause   = 15 * time.Second // at least, between one change and the next
)

// followOnAir keeps the last menu of every chat as things are now, only that one. It works only when something happens at
// the station, and writes to Telegram only when the text is really different. Changing a message makes no sound on the
// phone. If Telegram refuses, for example because they deleted the message, it stops until they open another menu.
func (s *Server) followOnAir() {
	ctx := s.app.Context()
	news, stop := s.app.Bus.Subscribe()
	defer stop()
	moved, done := map[uint]time.Time{}, map[uint]time.Time{} // stations with something new and when to look, and the last time
	soon := func(station uint, d time.Duration) {
		at := time.Now().Add(d)
		if next := done[station].Add(menuPause); next.After(at) {
			at = next
		}
		if was, ok := moved[station]; !ok || at.Before(was) {
			moved[station] = at
		}
	}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-news:
			switch e.Type {
			case "nowplaying", "status", "live", "message":
				soon(e.Station, 2*time.Second)
			case "listeners": // people come and go all the time
				soon(e.Station, time.Minute)
			}
		case <-tick.C:
			for id, at := range moved {
				if time.Now().After(at) {
					delete(moved, id)
					done[id] = time.Now()
					s.refreshMenus(ctx, id)
				}
			}
		}
	}
}

func (s *Server) refreshMenus(ctx context.Context, station uint) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error("unexpected error", "path", "telegram", "err", v)
		}
	}()
	b := s.app.TelegramBot()
	if b.Token == "" || s.app.Passive() {
		return
	}
	var ids []uint
	since := time.Now().Add(-menuFollows).Unix()
	s.app.DB.Model(&model.TelegramChat{}).Where("station_id = ? AND menu <> 0 AND menu_at > ?", station, since).Pluck("id", &ids)
	for _, id := range ids {
		func() {
			s.remote.turn.Lock()
			defer s.remote.turn.Unlock()
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			var row model.TelegramChat
			if s.app.DB.Where("id = ? AND station_id = ? AND menu <> 0", id, station).First(&row).Error != nil { // meanwhile they opened something else
				return
			}
			if who, err := s.app.UserByID(row.UserID); err == nil {
				c := &chat{s: s, ctx: ctx, bot: b, row: &row, user: who, lang: cmp.Or(who.Locale, row.Locale, "en"), quiet: true}
				c.menu(row.Menu)
			}
		}()
	}
}

type tgUser struct {
	ID       int64  `json:"id"`
	Name     string `json:"first_name"`
	Language string `json:"language_code"`
}

type tgMessage struct {
	ID   int64  `json:"message_id"`
	From tgUser `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Text  string  `json:"text"`
	Voice *tgFile `json:"voice"`
	Audio *tgFile `json:"audio"`
}

type tgFile struct {
	ID   string `json:"file_id"`
	Size int64  `json:"file_size"`
}

type tgUpdate struct {
	ID      int64      `json:"update_id"`
	Message *tgMessage `json:"message"`
	Press   *struct {
		ID      string     `json:"id"`
		From    tgUser     `json:"from"`
		Message *tgMessage `json:"message"`
		Data    string     `json:"data"`
	} `json:"callback_query"`
}

// listenTelegram asks Telegram for news. Nothing has to be reachable from outside.
func (s *Server) listenTelegram() {
	ctx, offset, said, whose := s.app.Context(), int64(0), "", ""
	pause := func(d time.Duration, changed <-chan struct{}) {
		select {
		case <-ctx.Done():
		case <-changed:
		case <-time.After(d):
		}
	}
	for ctx.Err() == nil {
		b, changed := s.app.TelegramBot(), s.app.BotChanged()
		if b.Token == "" || s.app.Passive() { // two servers cannot read the same bot: the main one does
			pause(time.Minute, changed)
			continue
		}
		if b.Name != whose { // each bot counts on its own
			offset, whose = 0, b.Name
		}
		var news []tgUpdate
		err := s.app.Telegram(ctx, b, "getUpdates", map[string]any{"offset": offset, "timeout": 50, "allowed_updates": []string{"message", "callback_query"}}, &news)
		if err != nil {
			if e := err.Error(); e != said && ctx.Err() == nil {
				slog.Warn("remote control on Telegram", "error", i18n.Error("en", err))
				said = e
			}
			pause(10*time.Second, changed)
			continue
		}
		said, offset = "", 0 // told once, it is enough: after a quiet week Telegram begins to count from another number, maybe a lower one
		for _, u := range news {
			offset = u.ID + 1
			s.answer(ctx, b, &u)
		}
	}
}

// chat is one conversation with a person of the station.
type chat struct {
	s    *Server
	ctx  context.Context
	bot  core.Bot
	row  *model.TelegramChat
	user *model.User
	lang string
	// quiet: nobody asked, so only what changed is sent
	quiet bool
}

type button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

func (s *Server) answer(ctx context.Context, b core.Bot, u *tgUpdate) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error("unexpected error", "path", "telegram", "err", v)
		}
	}()
	s.remote.turn.Lock()
	defer s.remote.turn.Unlock()
	m, from, press := u.Message, tgUser{}, ""
	if u.Press != nil {
		m, from, press = u.Press.Message, u.Press.From, u.Press.Data
	} else if m != nil {
		from = m.From
	}
	if m == nil || m.Chat.Type != "private" || m.Chat.ID != from.ID {
		return
	}
	c := &chat{s: s, ctx: ctx, bot: b, lang: cmp.Or(i18n.Match(from.Language), "en")}
	if code, ok := strings.CutPrefix(m.Text, "/start dj-"); ok && press == "" {
		c.connectDJ(strings.TrimSpace(code), from)
		return
	}
	if code, ok := strings.CutPrefix(m.Text, "/start "); ok && press == "" {
		c.connect(strings.TrimSpace(code), from)
		return
	}
	var row model.TelegramChat
	if s.app.DB.Where("chat_id = ?", m.Chat.ID).First(&row).Error == nil {
		if who, err := s.app.UserByID(row.UserID); err == nil {
			c.row, c.user, c.lang = &row, who, cmp.Or(who.Locale, c.lang)
		}
	}
	if c.row == nil {
		if press != "" {
			c.note(u.Press.ID, "")
		}
		if s.limit.Allow("tg:"+strconv.FormatInt(m.Chat.ID, 10), 3, time.Hour) {
			c.send(m.Chat.ID, 0, i18n.T(c.lang, "i_dont_know_you_yet"), nil)
		}
		return
	}
	if press != "" {
		c.press(u.Press.ID, m.ID, press)
		return
	}
	if f := m.Voice; f != nil || m.Audio != nil {
		if f == nil {
			f = m.Audio
		}
		c.recording(f)
		return
	}
	c.menu(0)
}

func (c *chat) connect(code string, from tgUser) {
	r := &c.s.remote
	r.mu.Lock()
	inv, ok := r.codes[code]
	delete(r.codes, code)
	r.mu.Unlock()
	if !ok || time.Now().After(inv.until) {
		c.send(from.ID, 0, i18n.T(c.lang, "this_link_is_no_longer_good"), nil)
		return
	}
	who, err := c.s.app.UserByID(inv.user)
	if err != nil {
		return
	}
	db := c.s.app.DB
	db.Where("chat_id = ?", from.ID).Delete(&model.TelegramChat{})
	row := &model.TelegramChat{ChatID: from.ID, UserID: who.ID, Name: clip(from.Name, 60), Locale: c.lang, Alerts: true, CreatedAt: time.Now()}
	if db.Create(row).Error != nil {
		return
	}
	c.row, c.user, c.lang = row, who, cmp.Or(who.Locale, c.lang)
	c.s.app.Audit(who, "create", "system", "", i18n.Note("remote_control_on_telegram"), 0, nil)
	c.send(from.ID, 0, "👋 "+i18n.T(c.lang, "you_are_connected_as_name", "name", cmp.Or(who.Name, who.Email)), nil)
	c.menu(0)
}

// send writes a message, or changes the one with that number. If that was the menu, it no longer is.
func (c *chat) send(to, edit int64, text string, keys [][]button) {
	if c.row != nil && edit != 0 && edit == c.row.Menu {
		c.keep(0)
	}
	_, _ = c.write(to, edit, text, keys)
}

// keep remembers which message is the menu, and that they are looking at it.
func (c *chat) keep(menu int64) {
	if now := time.Now().Unix(); c.row.Menu != menu || !c.quiet {
		c.row.Menu, c.row.MenuAt = menu, now
		c.s.app.DB.Model(c.row).Updates(map[string]any{"menu": menu, "menu_at": now})
	}
}

func (c *chat) write(to, edit int64, text string, keys [][]button) (id int64, err error) {
	in, method := map[string]any{"chat_id": to, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}, "sendMessage"
	if keys != nil {
		in["reply_markup"] = map[string]any{"inline_keyboard": keys}
	}
	if edit != 0 {
		in["message_id"], method = edit, "editMessageText"
	}
	var out struct {
		ID int64 `json:"message_id"`
	}
	if edit != 0 { // the number is known, and the answer does not matter
		err = c.s.app.Telegram(c.ctx, c.bot, method, in, nil)
	} else {
		err = c.s.app.Telegram(c.ctx, c.bot, method, in, &out)
	}
	if errors.Is(err, core.ErrTelegramGone) && c.row != nil {
		c.s.app.DB.Delete(c.row)
	}
	return out.ID, err
}

// note answers a button with a line at the top of the chat.
func (c *chat) note(id, text string) {
	_ = c.s.app.Telegram(c.ctx, c.bot, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": clip(text, 190)}, nil)
}

// do makes a request to OpenRegia in the name of this person.
func (c *chat) do(method, path string, body io.Reader, out any) error {
	r := httptest.NewRequestWithContext(context.WithValue(c.ctx, asUser{}, c.user), method, path, body)
	r.Header.Set("X-Language", c.lang)
	r.RemoteAddr = "127.0.0.1:0"
	w := httptest.NewRecorder()
	c.s.mux.ServeHTTP(w, r)
	if w.Code >= 300 || w.Code == http.StatusAccepted { // the second: it waits for somebody else, see two.go
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		return errors.New(cmp.Or(e.Error, http.StatusText(w.Code)))
	}
	if out != nil {
		return json.Unmarshal(w.Body.Bytes(), out)
	}
	return nil
}

func (c *chat) t(id string, args ...any) string { return i18n.T(c.lang, id, args...) }
func (c *chat) can(action string) bool          { return core.CanStation(c.user, c.row.StationID, action) }
func (c *chat) base() string                    { return "/api/stations/" + itoa(c.row.StationID) }

// stations are those this person works at. It also makes sure that one of them is chosen.
func (c *chat) stations() []model.Station {
	var all, mine []model.Station
	c.s.app.DB.Where("is_enabled").Order("name").Find(&all)
	chosen := false
	for _, st := range all {
		if core.CanStation(c.user, st.ID, "view") {
			mine = append(mine, st)
			chosen = chosen || st.ID == c.row.StationID
		}
	}
	if !chosen && len(mine) > 0 {
		c.choose(mine[0].ID)
	}
	return mine
}

func (c *chat) choose(station uint) {
	c.row.StationID = station
	c.s.app.DB.Model(c.row).Update("station_id", station)
}

func (c *chat) menu(edit int64) {
	list := c.stations()
	if len(list) == 0 {
		c.send(c.row.ChatID, edit, c.t("no_station_for_you_yet"), nil)
		return
	}
	var o struct {
		Station struct {
			Name string `json:"name"`
		} `json:"station"`
		Status struct {
			Running bool `json:"running"`
		} `json:"status"`
		OnAir *struct {
			Title  string `json:"title"`
			Artist string `json:"artist"`
		} `json:"on_air"`
		Listeners int `json:"listeners"`
		Elsewhere []struct {
			N int `json:"viewers"`
		} `json:"elsewhere"`
	}
	if err := c.do("GET", c.base()+"/overview", nil, &o); err != nil {
		if c.quiet {
			return
		}
		c.send(c.row.ChatID, edit, "⚠️ "+err.Error(), nil)
		return
	}
	text := []string{"📻 " + o.Station.Name}
	if o.Status.Running {
		text = append(text, "🔴 "+c.t("on_air"))
	} else {
		text = append(text, "⚫️ "+c.t("the_station_is_off"))
	}
	if o.OnAir != nil && o.Status.Running {
		text = append(text, "🎵 "+strings.Trim(o.OnAir.Artist+" – "+o.OnAir.Title, " –"))
	}
	text = append(text, "🎧 "+c.t("listeners")+": "+strconv.Itoa(o.Listeners))
	watching := 0
	for _, x := range o.Elsewhere {
		watching += x.N
	}
	if watching > 0 {
		text = append(text, "📺 "+c.t("live_video")+": "+strconv.Itoa(watching))
	}
	var keys [][]button
	add := func(ok bool, b ...button) {
		if ok {
			keys = append(keys, b)
		}
	}
	add(c.can("broadcast") && o.Status.Running, button{"⏭ " + c.t("skip_track"), "skip"})
	if c.can("studio") {
		var unread int64
		c.s.app.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND NOT is_read", c.row.StationID).Count(&unread)
		label := "💬 " + c.t("messages_from_listeners")
		if unread > 0 {
			label += " (" + strconv.FormatInt(unread, 10) + ")"
		}
		add(true, button{label, "messages"})
	}
	add(c.can("webhooks"), button{"🎥 " + c.t("live_video"), "lives"})
	add(c.can("broadcast") && !o.Status.Running, button{"▶️ " + c.t("go_on_air"), "start"})
	add(c.can("broadcast") && o.Status.Running, button{"⏹ " + c.t("stop_broadcasting"), "stop?"})
	add(len(list) > 1, button{"📻 " + c.t("change_station"), "stations"})
	bell := button{"🔔 " + c.t("alerts_are_on"), "bell"}
	if !c.row.Alerts {
		bell.Text = "🔕 " + c.t("alerts_are_off")
	}
	add(true, button{"🔄 " + c.t("refresh"), "menu"}, bell)
	r, now := &c.s.remote, fmt.Sprint(edit, text, keys)
	if c.quiet && r.last[c.row.ChatID] == now {
		return
	}
	id, err := c.write(c.row.ChatID, edit, strings.Join(text, "\n"), keys)
	switch {
	case err == nil && edit == 0:
		edit = id
	case err != nil && !strings.Contains(err.Error(), "is not modified"):
		if n := net.Error(nil); errors.As(err, &n) || errors.Is(err, io.EOF) || c.ctx.Err() != nil { // it did not answer: the next change will tell
			return
		}
		edit = 0
	}
	c.keep(edit)
	if r.last == nil {
		r.last = map[int64]string{}
	}
	r.last[c.row.ChatID] = fmt.Sprint(edit, text, keys)
}

func (c *chat) back() []button { return []button{{"⬅️ " + c.t("back"), "menu"}} }

func (c *chat) press(id string, message int64, data string) {
	c.stations()
	verb, arg, _ := strings.Cut(data, ":")
	act := func(done, path string) { // press, tell how it went, show how things are now
		if err := c.do("POST", c.base()+path, nil, nil); err != nil {
			c.note(id, "⚠️ "+err.Error())
			return
		}
		c.note(id, "✅ "+c.t(done))
		time.Sleep(1500 * time.Millisecond) // the next track needs a moment
		c.menu(message)
	}
	switch verb {
	case "skip":
		act("skip_track", "/skip")
	case "start":
		act("go_on_air", "/start")
	case "stop?":
		c.note(id, "")
		c.send(c.row.ChatID, message, "⏹ "+c.t("stop_broadcasting_question"), [][]button{{{"⏹ " + c.t("stop_broadcasting"), "stop"}}, c.back()})
	case "stop":
		act("stop_broadcasting", "/stop")
	case "messages":
		c.note(id, "")
		c.messages(message)
	case "lives":
		c.note(id, "")
		c.lives(message)
	case "live":
		n, on, _ := strings.Cut(arg, ":")
		num, _ := strconv.Atoi(n)
		if err := c.do("PUT", c.base()+"/lives/"+strconv.Itoa(num), strings.NewReader(`{"is_enabled":`+strconv.FormatBool(on == "1")+`}`), nil); err != nil {
			c.note(id, "⚠️ "+err.Error())
			return
		}
		c.note(id, "✅")
		time.Sleep(time.Second)
		c.lives(message)
	case "stations":
		c.note(id, "")
		keys := [][]button{}
		for _, st := range c.stations() {
			keys = append(keys, []button{{"📻 " + st.Name, "use:" + itoa(st.ID)}})
		}
		c.send(c.row.ChatID, message, c.t("change_station"), append(keys, c.back()))
	case "use":
		n, _ := strconv.ParseUint(arg, 10, 32)
		if core.CanStation(c.user, uint(n), "view") {
			c.choose(uint(n))
		}
		c.note(id, "")
		c.menu(message)
	case "bell":
		c.row.Alerts = !c.row.Alerts
		c.s.app.DB.Model(c.row).Update("alerts", c.row.Alerts)
		c.note(id, c.t(map[bool]string{true: "alerts_are_on", false: "alerts_are_off"}[c.row.Alerts]))
		c.menu(message)
	case "voice":
		c.use(id, message, arg)
	default:
		c.note(id, "")
		c.menu(message)
	}
}

// voiceMark tells the messages with a voice: the studio, or the control panel, is where they are listened to.
func voiceMark(m *model.StudioMessage) string {
	if m.Length == 0 {
		return ""
	}
	return fmt.Sprintf("🎙 %d:%02d ", int(m.Length)/60, int(m.Length)%60)
}

func (c *chat) messages(edit int64) {
	var in struct {
		Rows []model.StudioMessage `json:"rows"`
	}
	if err := c.do("GET", c.base()+"/messages", nil, &in); err != nil {
		c.send(c.row.ChatID, edit, "⚠️ "+err.Error(), [][]button{c.back()})
		return
	}
	text := "💬 " + c.t("no_messages")
	if n := min(len(in.Rows), 8); n > 0 {
		loc := c.s.app.Engine(c.row.StationID).Loc()
		lines := []string{}
		for i := n - 1; i >= 0; i-- { // the newest at the bottom, as in any chat
			m := in.Rows[i]
			mark := ""
			if !m.IsRead {
				mark = "🆕 "
			}
			lines = append(lines, mark+m.CreatedAt.In(loc).Format("15:04")+" "+cmp.Or(m.Name, "?")+": "+voiceMark(&m)+clip(m.Text, 400))
		}
		for text = strings.Join(lines, "\n\n"); len(utf16.Encode([]rune(text))) > 4096 && len(lines) > 1; text = strings.Join(lines, "\n\n") {
			lines = lines[1:] // Telegram takes no more than this, and an emoji counts for two
		}
		_ = c.do("POST", c.base()+"/messages/read", nil, nil)
	}
	c.send(c.row.ChatID, edit, text, [][]button{{{"🔄 " + c.t("refresh"), "messages"}}, c.back()})
}

func (c *chat) lives(edit int64) {
	var rows []struct {
		ID      uint   `json:"id"`
		Name    string `json:"name"`
		On      bool   `json:"is_enabled"`
		Status  string `json:"status"`
		Error   string `json:"error"`
		Viewers *int   `json:"viewers"`
	}
	if err := c.do("GET", c.base()+"/lives", nil, &rows); err != nil {
		c.send(c.row.ChatID, edit, "⚠️ "+err.Error(), [][]button{c.back()})
		return
	}
	lines, keys := []string{"🎥 " + c.t("live_video")}, [][]button{}
	for _, l := range rows {
		line, b := "⚫️ "+l.Name, button{"▶️ " + l.Name, "live:" + itoa(l.ID) + ":1"}
		if l.On {
			b = button{"⏹ " + l.Name, "live:" + itoa(l.ID) + ":0"}
			switch line = "🔴 " + l.Name; {
			case l.Error != "":
				line = "⚠️ " + l.Name + ": " + l.Error
			case l.Status != "on_air":
				line = "⏳ " + l.Name
			case l.Viewers != nil:
				line += ": 👁 " + strconv.Itoa(*l.Viewers)
			}
		}
		lines, keys = append(lines, line), append(keys, []button{b})
	}
	if len(rows) == 0 {
		lines = append(lines, c.t("no_live_videos_yet"))
	}
	c.send(c.row.ChatID, edit, strings.Join(lines, "\n"), append(keys, []button{{"🔄 " + c.t("refresh"), "lives"}}, c.back()))
}

// recording asks what to do with a voice message.
func (c *chat) recording(f *tgFile) {
	c.stations()
	if !c.can("media") || f.Size > 20<<20 {
		c.menu(0)
		return
	}
	c.s.remote.mu.Lock()
	if c.s.remote.voice == nil {
		c.s.remote.voice = map[int64]string{}
	}
	c.s.remote.voice[c.row.ChatID] = f.ID
	c.s.remote.mu.Unlock()
	keys := [][]button{}
	if c.can("broadcast") {
		keys = append(keys, []button{{"🎙 " + c.t("on_air_after_this_track"), "voice:next"}})
	}
	c.send(c.row.ChatID, 0, c.t("what_to_do_with_the_recording"), append(keys, []button{{"💾 " + c.t("keep_it_among_the_music"), "voice:"}}, []button{{"🗑 " + c.t("delete"), "voice:no"}}))
}

func (c *chat) use(id string, message int64, when string) {
	r := &c.s.remote
	r.mu.Lock()
	file := r.voice[c.row.ChatID]
	delete(r.voice, c.row.ChatID)
	r.mu.Unlock()
	if file == "" || when == "no" {
		c.note(id, "")
		c.send(c.row.ChatID, message, "🗑", nil)
		return
	}
	var sound bytes.Buffer
	err := c.s.app.TelegramFile(c.ctx, c.bot, file, &sound)
	if err == nil {
		err = c.do("POST", c.base()+"/voice?when="+when, &sound, nil)
	}
	if err != nil {
		c.note(id, "")
		c.send(c.row.ChatID, message, "⚠️ "+i18n.Error(c.lang, err), nil)
		return
	}
	c.note(id, "✅")
	c.send(c.row.ChatID, message, "✅ "+c.t(map[bool]string{true: "on_air_after_this_track", false: "keep_it_among_the_music"}[when == "next"]), nil)
}
