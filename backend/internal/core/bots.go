package core

import (
	"cmp"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
	"openregia/internal/vault"
)

// The calls of Telegram and Discord are the job of another program (the bots folder), in its own optional container.
// It asks for work every two seconds and says how things are going. The two share a secret, in a volume only they see.

type bots struct {
	mu     sync.Mutex
	token  string
	seen   time.Time
	looked time.Time // when somebody last had the page of the calls open
	states map[uint]*BotReport
	steps  map[uint]*BotStep  // sign-ins in progress. Never written to the database
	on     map[uint]time.Time // when each station was last on air
}

// BotReport is what the program says about an account.
type BotReport struct {
	model.BotState
	Detail     string `json:"detail"`
	Session    string `json:"session"`
	LoginSeq   int64  `json:"login_seq"`
	LoginError string `json:"login_error"`
	Calls      map[string]struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Detail string `json:"detail"`
		Since  int64  `json:"since"`
		People *int   `json:"people"`
	} `json:"calls"`
	Messages []BotMessage   `json:"messages"` // comments written where the lives are
	Watching map[string]int `json:"watching"` // people in the lives of these chats, -1 when there is no live
}

// BotStep is one step of the sign-in on Telegram.
type BotStep struct {
	Seq      int64  `json:"seq"`
	Phone    string `json:"phone,omitempty"`
	Code     string `json:"code,omitempty"`
	Password string `json:"password,omitempty"`
}

// BotWork is what an account has to do.
type BotWork struct {
	ID      uint           `json:"id"`
	Kind    string         `json:"kind"`
	Token   string         `json:"token"`
	APIID   int            `json:"api_id"`
	APIHash string         `json:"api_hash"`
	Session string         `json:"session"`
	Login   *BotStep       `json:"login"`
	Now     string         `json:"now"`
	Texts   map[string]any `json:"texts"`
	Calls   []BotCallWork  `json:"calls"`
	Watch   []string       `json:"watch"` // chats with a live of ours, whose viewers have to be counted
	Look    bool           `json:"look"`  // somebody is choosing a group: the list must be fresh
}
type BotCallWork struct {
	ID       uint   `json:"id"`
	Place    string `json:"place"`
	Video    bool   `json:"video"`
	Sound    int    `json:"sound"`  // kbps
	Joined   bool   `json:"joined"` // the same sound on the left and on the right
	Volume   int    `json:"volume"`
	URL      string `json:"url"`
	VideoURL string `json:"video_url"`
}

// startBots prepares the secret, if the volume shared with the bots is there.
func (a *App) startBots() {
	dir := os.Getenv("BOTS_DIR")
	if dir == "" {
		dir = "/bots"
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	p := filepath.Join(dir, "token")
	b, err := os.ReadFile(p)
	if err != nil || len(b) < 32 {
		r := make([]byte, 32)
		_, _ = rand.Read(r)
		b = []byte(hex.EncodeToString(r))
		if err := os.WriteFile(p, b, 0o600); err != nil {
			slog.Warn("the bots cannot be used", "error", err)
			return
		}
	}
	a.bots.mu.Lock()
	a.bots.token = strings.TrimSpace(string(b))
	a.bots.mu.Unlock()
}

// BotsAllowed tells whether a request comes from the program of the bots.
func (a *App) BotsAllowed(token string) bool {
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	return a.bots.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(a.bots.token)) == 1
}

// botsVideoPath is where the calls find the video of a station.
func (a *App) botsVideoPath(station uint) string {
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	return "/api/bots/video/" + a.bots.token + "/" + strconv.Itoa(int(station)) + "/"
}

// BotsOn tells whether that program is running.
func (a *App) BotsOn() bool {
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	return time.Since(a.bots.seen) < 15*time.Second
}

// keepSession remembers the signed-in Telegram account, which now and then renews what it signs in with.
func (a *App) keepSession(id uint, session string) {
	b := model.BotAccount{}
	if a.DB.Select("id", "session").First(&b, id).Error == nil && b.Session != session {
		b.Session = session
		a.DB.Select("Session").Updates(&b)
	}
}

// SyncBots takes the news from the bots and returns what they have to do. An error is not "nothing": they go on as they were.
func (a *App) SyncBots(reports map[uint]*BotReport) ([]BotWork, error) {
	a.bots.mu.Lock()
	a.bots.seen, a.bots.states = time.Now(), reports
	if a.bots.steps == nil {
		a.bots.steps = map[uint]*BotStep{}
	}
	if a.bots.on == nil {
		a.bots.on = map[uint]time.Time{}
	}
	for id, r := range reports {
		if s := a.bots.steps[id]; s != nil && s.Seq == r.LoginSeq {
			delete(a.bots.steps, id) // done: codes and passwords do not stay around
		}
	}
	a.bots.mu.Unlock()
	for id, r := range reports {
		a.BotChat(id, r.Messages)
		if r.Session != "" {
			a.keepSession(id, r.Session)
		}
	}
	var accounts []model.BotAccount
	work := []BotWork{}
	standby := a.StandbyState()
	if standby != nil && !standby.Active {
		return work, nil
	}
	if err := a.DB.Where("is_enabled").Order("id").Find(&accounts).Error; err != nil {
		return nil, err
	}
	for _, b := range accounts {
		if vault.Locked(b.Token) || vault.Locked(b.APIHash) || vault.Locked(b.Session) {
			continue
		}
		if standby != nil && b.Kind == "telegram" {
			continue // Telegram signs an account out if it connects from two servers at the same time
		}
		e := a.Engine(b.StationID)
		st, np := e.Station(), e.NowPlaying()
		w := BotWork{ID: b.ID, Kind: b.Kind, Token: b.Token, APIID: b.APIID, APIHash: b.APIHash, Session: b.Session, Calls: []BotCallWork{}, Texts: a.botTexts()}
		if np.Now != nil && np.Online {
			w.Now = np.Now.Text
		}
		if b.Kind == "telegram" {
			w.Watch = e.telegramLives()
		}
		a.bots.mu.Lock()
		w.Login, w.Look = a.bots.steps[b.ID], time.Since(a.bots.looked) < 15*time.Second
		token := a.bots.token
		if np.Online {
			a.bots.on[st.ID] = time.Now()
		}
		patience := 20 * time.Second // it is starting again: nobody leaves a call for that
		if r := reports[b.ID]; r != nil && len(r.Calls) > 0 {
			patience = 2 * time.Minute // who is in there already has sound all the same: see the carrier
		}
		back := st.IsEnabled && min(time.Since(a.bots.on[st.ID]), time.Since(a.Started)) < patience
		a.bots.mu.Unlock()
		if np.Online || back {
			for _, c := range e.Calls() {
				if c.AccountID != b.ID {
					continue
				}
				x := BotCallWork{ID: c.ID, Place: c.Place, Video: c.Video && b.Kind == "telegram", Sound: callSound(c.Sound), Joined: c.Sound == "light", Volume: c.Volume, URL: voices + token + "/" + strconv.Itoa(int(st.ID))}
				if x.Video {
					x.VideoURL = inside + a.botsVideoPath(st.ID) + "video.m3u8"
				}
				w.Calls = append(w.Calls, x)
				e.talk(token + "/" + strconv.Itoa(int(st.ID)))
			}
		}
		work = append(work, w)
	}
	return work, nil
}

// How the bots see this program: through the carrier, which is there while OpenRegia is replaced. Who asks for something waits for
// OpenRegia to be back, and the sound never stops.
const (
	inside = "http://carrier:8080"
	voices = "http://carrier:8090/voice/"
)

// callSounds are the qualities of the sound in a call of Telegram, in kbps. The apps of Telegram play one channel: at the lightest one
// the two are joined before they are compressed, and the bits are enough for what is heard.
var callSounds = map[string]int{"best": stream.OpusKbps, "balanced": 256, "light": 128}

func callSound(choice string) int { return cmp.Or(callSounds[choice], stream.OpusKbps) }

// botsSounds are the sounds that go next to the video in the calls, in kbps, from the best one: each call has its own.
func (e *Engine) botsSounds() []int {
	l := []int{}
	for _, c := range e.Calls() {
		if c.Video {
			l = append(l, callSound(c.Sound))
		}
	}
	slices.SortFunc(l, func(a, b int) int { return b - a })
	return slices.Compact(l)
}

// botsVideo tells whether some call shows the video of the station, and the best quality they ask for.
func (e *Engine) botsVideo() (quality, frames string, on bool) {
	best := 0
	for _, c := range e.Calls() {
		if lines, _ := strconv.Atoi(c.Quality); c.Video && lines >= best {
			quality, frames, on, best = c.Quality, c.Frames, true, lines
		}
	}
	return quality, frames, on
}

// CheckBotAccount and CheckBotCall clean up what people write.
func CheckBotAccount(b *model.BotAccount) error {
	b.Token, b.APIHash = strings.TrimSpace(b.Token), strings.TrimSpace(b.APIHash)
	switch b.Kind {
	case "telegram":
		if b.APIID <= 0 || len(b.APIHash) != 32 {
			return i18n.Err("the_api_id_or_hash_is_wrong")
		}
	case "discord":
		b.APIID, b.APIHash = 0, ""
	default:
		return i18n.Err("unknown_platform")
	}
	if len(b.Token) < 30 || strings.ContainsAny(b.Token, " \t\r\n\"'") {
		return i18n.Err("the_bot_token_is_wrong")
	}
	return nil
}

func CheckBotCall(c *model.BotCall) error {
	if n, err := strconv.ParseInt(c.Place, 10, 64); err != nil || n == 0 {
		return i18n.Err("choose_where_to_play")
	}
	if c.Volume < 1 || c.Volume > 200 {
		c.Volume = 100
	}
	if findQuality(c.Quality) == nil {
		c.Quality = "1080"
	}
	c.Frames = CleanFrames(c.Frames)
	if callSounds[c.Sound] == 0 {
		c.Sound = "best"
	}
	return nil
}

func (a *App) botTexts() map[string]any {
	return map[string]any{
		"commands":       map[string]string{"play": a.T("bot_play"), "video": a.T("bot_video"), "stop": a.T("bot_stop"), "now": a.T("bot_now")},
		"only_in_groups": a.T("bot_only_in_groups"), "only_admins": a.T("bot_only_admins"), "join_a_channel_first": a.T("bot_join_a_channel_first"),
	}
}

// BotLogin hands the bots one step of the sign-in.
func (a *App) BotLogin(id uint, s BotStep) {
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	if a.bots.steps == nil {
		a.bots.steps = map[uint]*BotStep{}
	}
	s.Seq = time.Now().UnixMilli()
	a.bots.steps[id] = &s
}

// ShowBot fills in how an account is doing.
func (a *App) ShowBot(b *model.BotAccount, lang string) {
	b.SignedIn = b.Session != ""
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	a.bots.looked = time.Now()
	r := a.bots.states[b.ID]
	if r == nil || !b.IsEnabled || time.Since(a.bots.seen) > 15*time.Second {
		b.State = &model.BotState{Status: "off", Places: []model.BotPlace{}}
		return
	}
	s := r.BotState
	if s.Error == "" {
		s.Error = r.LoginError
	}
	if err := explainBot(s.Error, r.Detail); err != nil {
		s.Error = i18n.Error(lang, err)
	}
	if a.bots.steps[b.ID] != nil {
		s.Need = "wait"
	}
	b.State = &s
}

// ShowCall fills in how a call is going.
func (a *App) ShowCall(c *model.BotCall, lang string) {
	c.Status = "off"
	c.Viewers, _ = a.Watching("call", c.ID)
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	r := a.bots.states[c.AccountID]
	if r == nil || !c.IsEnabled || time.Since(a.bots.seen) > 15*time.Second {
		return
	}
	s, ok := r.Calls[strconv.Itoa(int(c.ID))]
	if !ok {
		return
	}
	c.Status = s.Status
	if s.Since > 0 {
		t := time.Unix(s.Since, 0)
		c.Since = &t
	}
	if err := explainBot(s.Error, s.Detail); err != nil {
		c.Error = i18n.Error(lang, err)
	}
}

// botTroubles are what the program of the bots knows how to explain.
var botTroubles = i18n.Keys(
	"the_setup_is_not_finished",
	"the_api_id_or_hash_is_wrong",
	"the_bot_token_is_wrong",
	"telegram_does_not_know_this_number",
	"the_code_is_wrong",
	"the_code_has_expired",
	"the_password_is_wrong",
	"too_many_attempts_try_later",
	"the_account_signed_out",
	"start_the_call_or_make_the_account_admin",
	"the_account_is_not_in_the_group",
	"the_station_cannot_be_heard",
	"the_bot_cannot_see_the_channel",
	"the_bot_may_not_speak_there",
	"discord_does_not_answer",
	"the_bot_was_sent_away",
)

func explainBot(id, detail string) error {
	switch {
	case id == "":
		return nil
	case slices.Contains(botTroubles, id):
		return i18n.Err(i18n.Key(id))
	}
	return i18n.Err("the_service_answered_error", "error", detail)
}

// BotCommand does what somebody asked in a chat, and returns the answer to write there.
func (a *App) BotCommand(account uint, command, place, title string) (string, error) {
	var b model.BotAccount
	if err := a.DB.First(&b, account).Error; err != nil {
		return "", err
	}
	e := a.Engine(b.StationID)
	st, np := e.Station(), e.NowPlaying()
	page := np.PublicURL
	switch command {
	case "start", "help":
		return a.T("bot_hello", "name", st.Name) + "\n\n/play " + a.T("bot_play") + "\n/video " + a.T("bot_video") + "\n/stop " + a.T("bot_stop") + "\n/now " + a.T("bot_now"), nil
	case "now":
		if !np.Online || np.Now == nil {
			return a.T("bot_off_air", "name", st.Name), nil
		}
		s := np.Now.Text
		if np.Next != nil {
			s += "\n" + a.T("next_track_name", "name", np.Next.Text)
		}
		return s + "\n" + page, nil
	case "play", "video":
		if place == "" {
			return a.T("bot_only_in_groups"), nil
		}
		if b.Kind == "telegram" && b.Session == "" {
			return a.T("bot_no_account_yet"), nil
		}
		var c model.BotCall
		if a.DB.Where("account_id = ? AND place = ?", b.ID, place).First(&c).Error != nil {
			c = model.BotCall{StationID: b.StationID, AccountID: b.ID, Place: place, Quality: "1080", Volume: 100, Asked: true}
		}
		// Anyone can put the bot in a group of their own, where they are in charge: a new place starts with a yes from here.
		c.Asked = c.Asked && !b.Open
		c.IsEnabled, c.Video = !c.Asked, command == "video"
		if title != "" {
			c.Title = Clip(OneLine(title), 200)
		}
		if err := a.DB.Save(&c).Error; err != nil {
			return "", err
		}
		if c.Asked {
			a.DB.Exec("DELETE FROM bot_calls WHERE asked AND account_id = ? AND id NOT IN (SELECT id FROM bot_calls WHERE asked AND account_id = ? ORDER BY id DESC LIMIT 20)", b.ID, b.ID)
			return a.T("bot_ask_first", "name", st.Name), nil
		}
		e.SyncVideo()
		if !np.Online {
			return a.T("bot_off_air", "name", st.Name), nil
		}
		return a.T("bot_here_i_come", "name", st.Name), nil
	case "stop", "closed":
		a.DB.Model(&model.BotCall{}).Where("account_id = ? AND place = ?", b.ID, place).Update("is_enabled", false)
		e.SyncVideo()
		if command == "stop" {
			return a.T("bot_bye"), nil
		}
	}
	return "", nil
}
