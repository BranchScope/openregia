package core

import (
	"bufio"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// The comments of every platform where the station is live, in one list. They stay in memory only: nobody asked those
// who write to be remembered.

type ChatMessage struct {
	ID       string    `json:"id"`
	Platform string    `json:"platform"`
	Place    string    `json:"place"` // the name of the live
	Author   string    `json:"author"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
}

// ChatSource tells how the chat of a live is doing.
type ChatSource struct {
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Error    string `json:"error"` // why it does not arrive
}

type chatRoom struct {
	mu      sync.Mutex
	list    []ChatMessage
	seen    map[string]bool
	asked   time.Time // somebody was looking
	sources map[uint]*chatSource
	shown   *video.Comment
	until   time.Time
}

type chatSource struct {
	live model.LiveVideo
	stop context.CancelFunc
	err  error
}

const (
	chatKept  = 300
	chatShown = 12 * time.Second // how long a comment stays in the video
)

var (
	twitchChat = first(os.Getenv("TWITCH_CHAT"), "tls://irc.chat.twitch.tv:6697")
	youtubeAPI = first(os.Getenv("YOUTUBE_API"), "https://www.googleapis.com/youtube/v3/")
	kickAPI    = first(os.Getenv("KICK_API"), "https://api.kick.com/public/v1/")
)

// AddChat takes a comment that has just arrived.
func (e *Engine) AddChat(m ChatMessage) {
	m.Text, m.Author = short(strings.TrimSpace(m.Text), 500), short(strings.TrimSpace(m.Author), 80)
	if m.Text == "" {
		return
	}
	if m.At.IsZero() {
		m.At = time.Now()
	}
	if e.voteFromChat(&m) { // a number is not worth a line in front of the host
		return
	}
	m.ID = m.Platform + " " + first(m.ID, Token(8))
	r := &e.chat
	r.mu.Lock()
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	if r.seen[m.ID] {
		r.mu.Unlock()
		return
	}
	r.seen[m.ID] = true
	if r.list = append(r.list, m); len(r.list) > chatKept {
		delete(r.seen, r.list[0].ID)
		r.list = r.list[1:]
	}
	r.mu.Unlock()
	e.app.Bus.Publish(e.id, "chat", m, false)
}

// Chat gives the latest comments, and says where they come from.
func (e *Engine) Chat() ([]ChatMessage, []ChatSource, *video.Comment) {
	r := &e.chat
	r.mu.Lock()
	r.asked = time.Now()
	list, src := append([]ChatMessage{}, r.list...), []ChatSource{}
	for _, s := range r.sources {
		x := ChatSource{Platform: s.live.Platform, Name: s.live.Name}
		if s.err != nil {
			x.Error = i18n.Pack(s.err)
		}
		src = append(src, x)
	}
	r.mu.Unlock()
	slices.SortFunc(src, func(a, b ChatSource) int { return strings.Compare(a.Platform+a.Name, b.Platform+b.Name) })
	return list, src, e.Comment()
}

// Comment is what the video is showing now, if anything.
func (e *Engine) Comment() *video.Comment {
	e.chat.mu.Lock()
	defer e.chat.mu.Unlock()
	if time.Now().After(e.chat.until) {
		return nil
	}
	return e.chat.shown
}

// ShowComment puts a comment in the video for a while. An empty id takes it away.
func (e *Engine) ShowComment(id string) error {
	r := &e.chat
	r.mu.Lock()
	r.shown, r.until = nil, time.Time{}
	if id != "" {
		i := slices.IndexFunc(r.list, func(m ChatMessage) bool { return m.ID == id })
		if i < 0 {
			r.mu.Unlock()
			return i18n.Err("that_comment_is_no_longer_there")
		}
		r.shown, r.until = &video.Comment{Author: r.list[i].Author, Text: r.list[i].Text}, time.Now().Add(chatShown)
	}
	r.mu.Unlock()
	e.RefreshVideo()
	if id != "" {
		time.AfterFunc(chatShown+100*time.Millisecond, func() {
			if e.Comment() == nil {
				e.RefreshVideo()
			}
		})
	}
	return nil
}

// followChats runs every few seconds: it opens the chat of the lives on air and closes the others.
func (a *App) followChats() {
	for _, id := range a.stationIDs() {
		e := a.Engine(id)
		on := map[uint]model.LiveVideo{}
		if e.Running() {
			states, _ := e.VideoStates()
			var lives []model.LiveVideo
			a.DB.Where("station_id = ? AND is_enabled", id).Find(&lives)
			for _, l := range lives {
				if s, ok := states[strconv.Itoa(int(l.ID))]; ok && s.Status == video.OnAir {
					on[l.ID] = l
				}
			}
		}
		r := &e.chat
		r.mu.Lock()
		for k, s := range r.sources {
			if l, ok := on[k]; !ok || l.Channel != s.live.Channel || l.AppID != s.live.AppID || l.AppSecret != s.live.AppSecret || l.Key != s.live.Key {
				s.stop()
				delete(r.sources, k)
			}
		}
		for k, l := range on {
			if r.sources[k] != nil {
				continue
			}
			ctx, stop := context.WithCancel(a.ctx)
			s := &chatSource{live: l, stop: stop}
			if r.sources == nil {
				r.sources = map[uint]*chatSource{}
			}
			r.sources[k] = s
			go e.followChat(ctx, s)
		}
		r.mu.Unlock()
	}
}

func (e *Engine) followChat(ctx context.Context, s *chatSource) {
	read := map[string]func(context.Context, *model.LiveVideo, func()) error{"twitch": e.twitchChat, "youtube": e.youtubeChat, "kick": e.kickChat, "telegram": e.telegramChat}[s.live.Platform]
	set := func(err error) { e.chat.mu.Lock(); s.err = err; e.chat.mu.Unlock() }
	if read == nil {
		set(i18n.Err("this_platform_keeps_its_comments_to_itself"))
		return
	}
	for wait := 5 * time.Second; ctx.Err() == nil; wait = min(wait*2, 2*time.Minute) {
		start := time.Now()
		err := read(ctx, &s.live, func() { set(nil) })
		if ctx.Err() != nil {
			return
		}
		set(forChat(err))
		if time.Since(start) > time.Minute {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// forChat says it for who is waiting for the comments: the same accounts and keys also count the viewers.
func forChat(err error) error {
	switch {
	case errors.Is(err, errAccount):
		return i18n.Err("to_read_the_comments_link_a_telegram_account")
	case errors.Is(err, errNoKeys):
		return i18n.Err("to_read_the_comments_add_the_channel_and_the_key")
	case errors.Is(err, errSilent):
		return i18n.Err("this_platform_keeps_its_comments_to_itself")
	}
	return err
}

// ------------------------------------------------ Twitch: its chat is open to whoever wants to read it, without an account

func (e *Engine) twitchChat(ctx context.Context, l *model.LiveVideo, ok func()) error {
	if l.Channel == "" {
		return i18n.Err("write_the_name_of_the_channel")
	}
	u, err := url.Parse(twitchChat)
	if err != nil {
		return err
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	c, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return i18n.Err("the_platform_does_not_answer")
	}
	defer c.Close()
	if u.Scheme == "tls" {
		c = tls.Client(c, &tls.Config{ServerName: u.Hostname()})
	}
	defer context.AfterFunc(ctx, func() { c.Close() })()
	fmt.Fprintf(c, "CAP REQ :twitch.tv/tags\r\nNICK justinfan%d\r\nJOIN #%s\r\n", 10000+time.Now().UnixNano()%80000, l.Channel)
	in := bufio.NewReaderSize(c, 1<<16)
	for {
		_ = c.SetReadDeadline(time.Now().Add(7 * time.Minute)) // it says something every five
		line, err := in.ReadString('\n')
		if err != nil {
			return i18n.Err("the_platform_does_not_answer")
		}
		line = strings.TrimRight(line, "\r\n")
		if rest, is := strings.CutPrefix(line, "PING"); is {
			fmt.Fprintf(c, "PONG%s\r\n", rest)
			continue
		}
		if m, is := parseTwitch(line); is {
			m.Place = l.Name
			e.AddChat(m)
		} else if strings.Contains(line, " JOIN #") {
			ok()
		}
	}
}

// parseTwitch reads "@display-name=Anna;id=x;… :anna!anna@anna.tmi.twitch.tv PRIVMSG #radio :Hello".
func parseTwitch(line string) (ChatMessage, bool) {
	m := ChatMessage{Platform: "twitch"}
	tags := map[string]string{}
	if strings.HasPrefix(line, "@") {
		t, rest, ok := strings.Cut(line[1:], " ")
		if !ok {
			return m, false
		}
		for _, x := range strings.Split(t, ";") {
			k, v, _ := strings.Cut(x, "=")
			tags[k] = v
		}
		line = rest
	}
	from, rest, ok := strings.Cut(strings.TrimPrefix(line, ":"), " PRIVMSG ")
	if !ok {
		return m, false
	}
	_, text, ok := strings.Cut(rest, " :")
	if !ok {
		return m, false
	}
	nick, _, _ := strings.Cut(from, "!")
	m.ID, m.Author = tags["id"], first(strings.NewReplacer(`\s`, " ", `\:`, ";", `\\`, `\`).Replace(tags["display-name"]), nick)
	m.Text = strings.TrimSuffix(strings.TrimPrefix(text, "\x01ACTION "), "\x01")
	return m, true
}

// ------------------------------------------------ YouTube: every question costs, so it is asked only while somebody looks

func (e *Engine) youtubeChat(ctx context.Context, l *model.LiveVideo, ok func()) error {
	if l.Channel == "" || l.AppSecret == "" {
		return errNoKeys
	}
	hdr := map[string]string{"X-Goog-Api-Key": l.AppSecret}
	if _, err := e.app.countYouTube(l); err != nil { // it finds which video is live
		return err
	}
	e.app.viewers.mu.Lock()
	id := e.app.viewers.lives[youtubeKey(l)]
	e.app.viewers.mu.Unlock()
	var v struct {
		Items []struct {
			Live struct {
				Chat string `json:"activeLiveChatId"`
			} `json:"liveStreamingDetails"`
		}
	}
	if _, err := e.app.ask("GET", youtubeAPI+"videos?part=liveStreamingDetails&id="+url.QueryEscape(first(id, l.Channel)), hdr, nil, &v); err != nil {
		return err
	}
	if len(v.Items) == 0 || v.Items[0].Live.Chat == "" {
		return i18n.Err("the_chat_of_this_live_is_off")
	}
	ok()
	page := ""
	for ctx.Err() == nil {
		e.chat.mu.Lock()
		looking := time.Since(e.chat.asked) < time.Minute
		e.chat.mu.Unlock()
		wait := 5 * time.Second
		if looking {
			var r struct {
				Next  string `json:"nextPageToken"`
				Wait  int    `json:"pollingIntervalMillis"`
				Items []struct {
					ID      string
					Snippet struct {
						Text string    `json:"displayMessage"`
						At   time.Time `json:"publishedAt"`
					}
					Author struct {
						Name string `json:"displayName"`
					} `json:"authorDetails"`
				}
			}
			if _, err := e.app.ask("GET", youtubeAPI+"liveChat/messages?part=snippet,authorDetails&maxResults=200&liveChatId="+url.QueryEscape(v.Items[0].Live.Chat)+"&pageToken="+url.QueryEscape(page), hdr, nil, &r); err != nil {
				return err
			}
			for _, x := range r.Items {
				e.AddChat(ChatMessage{ID: x.ID, Platform: "youtube", Place: l.Name, Author: x.Author.Name, Text: x.Snippet.Text, At: x.Snippet.At})
			}
			page, wait = r.Next, max(time.Duration(r.Wait)*time.Millisecond, 10*time.Second)
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	return nil
}

// ------------------------------------------------ Kick: it calls this server for every comment, at the address written in its app

func (e *Engine) kickChat(ctx context.Context, l *model.LiveVideo, ok func()) error {
	if !strings.HasPrefix(e.app.Settings().BaseURL, "https://") {
		return i18n.Err("kick_sends_its_comments_only_to_https")
	}
	var ch struct {
		Data []struct {
			User int `json:"broadcaster_user_id"`
		} `json:"data"`
	}
	if err := e.app.asApp(l, "https://id.kick.com/oauth/token", kickAPI+"channels?slug="+url.QueryEscape(l.Channel), &ch); err != nil {
		return err
	}
	if len(ch.Data) == 0 {
		return errChannel
	}
	e.app.viewers.mu.Lock()
	tok := e.app.viewers.tokens["kick "+l.AppID+" "+l.AppSecret].value
	e.app.viewers.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"broadcaster_user_id": ch.Data[0].User, "method": "webhook", "events": []any{map[string]any{"name": "chat.message.sent", "version": 1}}})
	if err := e.app.do("POST", kickAPI+"events/subscriptions", "application/json", strings.NewReader(string(b)), map[string]string{"Authorization": "Bearer " + tok}, nil); err != nil {
		return err
	}
	ok()
	<-ctx.Done()
	return nil
}

// KickEvent takes a comment that Kick delivers. Its signature says that it really comes from there.
func (a *App) KickEvent(id, at, signature string, body []byte) error {
	if t, err := time.Parse(time.RFC3339, at); err != nil || time.Since(t).Abs() > 10*time.Minute {
		return i18n.Err("this_request_is_too_old")
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return err
	}
	key, err := a.kickKey()
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(id + "." + at + "." + string(body)))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return err
	}
	var m struct {
		ID      string `json:"message_id"`
		Channel struct {
			Slug string `json:"channel_slug"`
		} `json:"broadcaster"`
		Sender struct {
			Name string `json:"username"`
		} `json:"sender"`
		Text string `json:"content"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return err
	}
	var lives []model.LiveVideo
	a.DB.Where("platform = 'kick' AND is_enabled AND channel = ?", strings.ToLower(m.Channel.Slug)).Find(&lives)
	for _, l := range lives {
		a.Engine(l.StationID).AddChat(ChatMessage{ID: m.ID, Platform: "kick", Place: l.Name, Author: m.Sender.Name, Text: m.Text})
	}
	return nil
}

func (a *App) kickKey() (*rsa.PublicKey, error) {
	a.kick.mu.Lock()
	defer a.kick.mu.Unlock()
	if a.kick.key != nil && time.Since(a.kick.at) < 24*time.Hour {
		return a.kick.key, nil
	}
	if time.Since(a.kick.tried) < 30*time.Second { // anyone can knock here: Kick isn't to be asked every time
		return nil, i18n.Err("the_platform_does_not_answer")
	}
	a.kick.tried = time.Now()
	var r struct {
		Data struct {
			Key string `json:"public_key"`
		} `json:"data"`
	}
	if _, err := a.ask("GET", kickAPI+"public-key", nil, nil, &r); err != nil {
		return nil, err
	}
	p, _ := pem.Decode([]byte(r.Data.Key))
	if p == nil {
		return nil, i18n.Err("the_platform_does_not_answer")
	}
	k, err := x509.ParsePKIXPublicKey(p.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := k.(*rsa.PublicKey)
	if !ok {
		return nil, i18n.Err("the_platform_does_not_answer")
	}
	a.kick.key, a.kick.at = pub, time.Now()
	return pub, nil
}

type kickKey struct {
	mu    sync.Mutex
	key   *rsa.PublicKey
	at    time.Time
	tried time.Time
}

// ------------------------------------------------ Telegram: the linked account reads the chat where the live is

func (e *Engine) telegramChat(ctx context.Context, l *model.LiveVideo, ok func()) error {
	for ctx.Err() == nil {
		if _, err := e.app.countTelegram(l); err != nil && !errors.Is(err, errNotLive) {
			return err
		}
		ok()
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Second):
		}
	}
	return nil
}

// BotChat takes the comments that the account of a station has read.
func (a *App) BotChat(account uint, list []BotMessage) {
	if len(list) == 0 {
		return
	}
	var b model.BotAccount
	if a.DB.Select("id", "station_id").First(&b, account).Error != nil {
		return
	}
	var lives []model.LiveVideo
	a.DB.Where("station_id = ? AND platform = 'telegram' AND is_enabled", b.StationID).Find(&lives)
	for _, m := range list {
		for i := range lives {
			if telegramChat(&lives[i]) == m.Chat {
				a.Engine(b.StationID).AddChat(ChatMessage{ID: m.ID, Platform: "telegram", Place: lives[i].Name, Author: m.Author, Text: m.Text, At: time.Unix(m.At, 0)})
				break
			}
		}
	}
	slog.Debug("comments from Telegram", "station", b.StationID, "n", len(list))
}

type BotMessage struct {
	Chat   string `json:"chat"`
	ID     string `json:"id"`
	Author string `json:"author"`
	Text   string `json:"text"`
	At     int64  `json:"at"`
}
