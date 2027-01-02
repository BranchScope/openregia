package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The remote control: a Telegram bot of yours, which talks in private with the people who work at the station. Whoever
// connects can do there what their account may do here. See api/remote.go for what the bot says.

type telegram struct {
	mu    sync.Mutex
	read  bool
	bot   Bot
	again chan struct{} // the token changed
}

// Bot is the remote control as it is kept in the settings.
type Bot struct {
	Token string `json:"token"`
	Name  string `json:"name"` // the username, without @
}

var telegramAPI = strings.TrimRight(cmp.Or(os.Getenv("TELEGRAM_API"), "https://api.telegram.org"), "/")

var botToken = regexp.MustCompile(`^\d{5,20}:[A-Za-z0-9_-]{20,80}$`)

// TelegramBot returns the bot of the remote control. The token is empty when there is none.
func (a *App) TelegramBot() Bot {
	a.telegram.mu.Lock()
	defer a.telegram.mu.Unlock()
	if !a.telegram.read {
		var row model.SettingRow
		q := a.DB.Where("key = 'telegram'").Limit(1).Find(&row)
		if q.Error != nil {
			return Bot{}
		}
		if q.RowsAffected > 0 {
			_ = json.Unmarshal(row.Value, &a.telegram.bot)
			a.telegram.bot.Token, _ = a.Keys.Open("telegram.token", a.telegram.bot.Token)
		}
		a.telegram.read = true
	}
	return a.telegram.bot
}

// BotChanged closes when somebody chooses another bot.
func (a *App) BotChanged() <-chan struct{} {
	a.telegram.mu.Lock()
	defer a.telegram.mu.Unlock()
	if a.telegram.again == nil {
		a.telegram.again = make(chan struct{})
	}
	return a.telegram.again
}

// SetTelegramBot checks a token and keeps it. An empty one turns the remote control off.
func (a *App) SetTelegramBot(token string) error {
	b := Bot{Token: strings.TrimSpace(token)}
	if b.Token != "" {
		if !botToken.MatchString(b.Token) {
			return i18n.Err("the_bot_token_is_wrong")
		}
		var me struct {
			Username string `json:"username"`
		}
		if err := a.Telegram(a.ctx, b, "getMe", nil, &me); err != nil {
			return err
		}
		b.Name = me.Username
	}
	if err := putRow(a.DB, "telegram", Bot{Token: a.Keys.Seal("telegram.token", b.Token), Name: b.Name}); err != nil {
		return err
	}
	if old := a.TelegramBot(); old.Name != b.Name { // a bot can only write to who wrote to it first
		a.DB.Where("true").Delete(&model.TelegramChat{})
	}
	a.telegram.mu.Lock()
	defer a.telegram.mu.Unlock()
	a.telegram.bot, a.telegram.read = b, true
	if a.telegram.again != nil {
		close(a.telegram.again)
		a.telegram.again = nil
	}
	return nil
}

var (
	ErrTelegramBusy = errors.New("another program reads the messages of this bot")
	ErrTelegramGone = errors.New("the chat was closed")
)

// later is an error that may go away by itself: the line is down, or Telegram is busy.
type later struct{ error }

func (l later) Unwrap() error { return l.error }

// Telegram calls the Bot API. The token never ends up in an error, and so never in the logs.
func (a *App) Telegram(ctx context.Context, b Bot, method string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, telegramAPI+"/bot"+b.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return i18n.Err("the_bot_token_is_wrong")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.patient.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return later{err}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	var r struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	_ = json.Unmarshal(raw, &r)
	switch {
	case r.OK && out != nil:
		return json.Unmarshal(r.Result, out)
	case r.OK:
		return nil
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusNotFound:
		return i18n.Err("the_bot_token_is_wrong")
	case res.StatusCode == http.StatusConflict:
		return ErrTelegramBusy
	case res.StatusCode == http.StatusForbidden:
		return ErrTelegramGone
	}
	err = errors.New("Telegram: " + cmp.Or(r.Description, res.Status))
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
		return later{err}
	}
	return err
}

// TelegramFile downloads what somebody sent to the bot. Telegram stops at 20 MB.
func (a *App) TelegramFile(ctx context.Context, b Bot, id string, to io.Writer) error {
	var f struct {
		Path string `json:"file_path"`
	}
	if err := a.Telegram(ctx, b, "getFile", map[string]string{"file_id": id}, &f); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, telegramAPI+"/file/bot"+b.Token+"/"+f.Path, nil)
	if err != nil {
		return i18n.Err("the_platform_does_not_answer")
	}
	res, err := a.patient.Do(req)
	if err != nil {
		return i18n.Err("the_platform_does_not_answer")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return i18n.Err("the_platform_does_not_answer")
	}
	_, err = io.Copy(to, io.LimitReader(res.Body, 25<<20))
	return err
}

// chat is somebody who wants to know what happens at a station.
type chat struct {
	model.TelegramChat
	lang string
}

func (a *App) chatsOf(station uint, action string) (out []chat) {
	var l []model.TelegramChat
	a.DB.Where("alerts").Order("id").Find(&l)
	for _, c := range l {
		if u, err := a.UserByID(c.UserID); err == nil && CanStation(u, station, action) {
			out = append(out, chat{c, cmp.Or(u.Locale, c.Locale)})
		}
	}
	return out
}

func (a *App) writeTo(c *chat, text string) error {
	err := a.Telegram(a.ctx, a.TelegramBot(), "sendMessage", map[string]any{"chat_id": c.ChatID, "text": text}, nil)
	if errors.Is(err, ErrTelegramGone) {
		a.DB.Delete(&c.TelegramChat)
	}
	return err
}

var tellAgain = []time.Duration{15 * time.Second, 2 * time.Minute}

// Tell writes to the people of a station who want to know, each in their own language: on their devices and on Telegram. It returns at once.
func (a *App) Tell(station uint, action string, text func(lang string) string) {
	a.TellDevices(TeamNews{Station: station, Kind: kindFor(station, action), Action: action, Text: text})
	if a.TelegramBot().Token == "" {
		return
	}
	go func() { a.tellAll(a.chatsOf(station, action), text) }()
}

func (a *App) tellAll(who []chat, text func(lang string) string) {
	defer caught("telegram")
	for _, wait := range append([]time.Duration{0}, tellAgain...) { // a notice is written once: when the line is down it must not get lost
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(wait):
		}
		who = slices.DeleteFunc(who, func(c chat) bool { return !errors.As(a.writeTo(&c, text(c.lang)), new(later)) })
		if len(who) == 0 {
			return
		}
	}
	slog.Warn("a notice on Telegram did not get through", "people", len(who))
}
