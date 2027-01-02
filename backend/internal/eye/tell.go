package eye

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/letter"
)

// Means is how an eye writes to people by itself, without the server it looks at.
type Means struct {
	API   string         `json:"api"`   // of Telegram
	Token string         `json:"token"` // of the bot
	Chats []Chat         `json:"chats"`
	Mail  *letter.Server `json:"mail"`
	To    []string       `json:"to"`
	Lang  string         `json:"lang"` // of the mails
}

type Chat struct {
	ID   int64  `json:"id"`
	Lang string `json:"lang"`
}

// Words are the texts, in the languages of who reads them.
type Words func(lang, id string) string

// Texts are the ids of the words that an eye needs.
var Texts = map[string]string{Gone: "eye_gone", Cert: "eye_cert", Stream: "eye_stream", Still: "eye_still", Quiet: "eye_quiet", Page: "eye_page", Began: "eye_began", Back: "eye_back", Ends: "eye_ends", Try: "eye_try", Missed: "eye_missed", "lost": "eye_lost"}

// Text writes some news for a person.
func (n News) Text(say Words, lang, station string, minutes int, here *time.Location) string {
	when := func(t time.Time) string {
		if t = t.In(here); time.Since(t).Abs() > 12*time.Hour {
			return t.Format("2006-01-02 15:04")
		}
		return t.Format("15:04")
	}
	id := n.What
	switch id {
	case Gone, Cert, Stream, Still, Quiet, Page:
		id = "lost"
	}
	s := strings.NewReplacer("{what}", say(lang, Texts[n.What])).Replace(say(lang, Texts[id]))
	code := ""
	if n.Code > 0 {
		code = " (" + strconv.Itoa(n.Code) + ")"
	}
	return strings.NewReplacer("{station}", station, "{code}", code, "{from}", when(n.From), "{to}", when(n.To), "{day}", n.To.In(here).Format("2006-01-02"), "{minutes}", strconv.Itoa(minutes)).Replace(s)
}

// Tell writes some news to who did not get it yet.
func (m *Means) Tell(ctx context.Context, c *http.Client, n *News, text func(lang string) string) error {
	var all []error
	to := func(name string, send func() error) {
		if slices.Contains(n.Had, name) {
			return
		}
		err := send()
		if err == nil || errors.As(err, new(letter.Partly)) || errors.As(err, new(never)) {
			n.Had = append(n.Had, name)
		}
		if err != nil {
			all = append(all, err)
		}
	}
	for _, x := range m.Chats {
		to(strconv.FormatInt(x.ID, 10), func() error { return m.telegram(ctx, c, x.ID, text(x.Lang)) })
	}
	if m.Mail != nil && len(m.To) > 0 {
		to("mail", func() error {
			s := text(m.Lang)
			return m.Mail.Send(m.To, s, s+"\n", "")
		})
	}
	if len(all) > 0 {
		return all[0]
	}
	return nil
}

// Why writes down what went wrong, for the server to translate.
func Why(err error) string {
	var said *i18n.Message
	switch {
	case err == nil:
		return ""
	case errors.As(err, &said):
		return i18n.Pack(said)
	case errors.As(err, new(letter.Down)):
		return i18n.Note("the_email_server_cant_be_reached", "error", err.Error())
	}
	return err.Error()
}

// Done tells whether everybody got it.
func (m *Means) Done(n *News) bool {
	return (m.Mail == nil || len(m.To) == 0 || slices.Contains(n.Had, "mail")) && !slices.ContainsFunc(m.Chats, func(x Chat) bool { return !slices.Contains(n.Had, strconv.FormatInt(x.ID, 10)) })
}

// never is an answer that will not change: the chat was closed, the bot has another token.
type never struct{ error }

func (m *Means) telegram(ctx context.Context, c *http.Client, chat int64, text string) error {
	ctx, done := context.WithTimeout(ctx, 30*time.Second)
	defer done()
	b, _ := json.Marshal(map[string]any{"chat_id": chat, "text": text})
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, m.API+"/bot"+m.Token+"/sendMessage", bytes.NewReader(b))
	if err != nil {
		return never{errors.New("Telegram: wrong address")}
	}
	r.Header.Set("Content-Type", "application/json")
	a, err := c.Do(r)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) { // the address has the token in it
			err = u.Err
		}
		return fmt.Errorf("Telegram: %w", err)
	}
	defer a.Body.Close()
	switch {
	case a.StatusCode == http.StatusOK:
		return nil
	case a.StatusCode == http.StatusTooManyRequests || a.StatusCode >= 500:
		return errors.New("Telegram: " + a.Status)
	}
	return never{errors.New("Telegram: " + a.Status)}
}

// Here tells whether the line of this side works: it tries the door of who has to carry the news. With that closed there would be
// nobody to tell anyway.
func (m *Means) Here(ctx context.Context) bool {
	var doors []string
	if u, err := url.Parse(m.API); err == nil && len(m.Chats) > 0 {
		port := u.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
		}
		doors = append(doors, net.JoinHostPort(u.Hostname(), port))
	}
	if m.Mail != nil && len(m.To) > 0 {
		doors = append(doors, net.JoinHostPort(m.Mail.Host, strconv.Itoa(m.Mail.Port)))
	}
	d := net.Dialer{Timeout: 8 * time.Second}
	for _, x := range doors {
		if c, err := d.DialContext(ctx, "tcp", x); err == nil {
			c.Close()
			return true
		}
	}
	return len(doors) == 0
}

// Write puts some news among those to be sent.
func (s *State) Write(l ...News) {
	for _, n := range l {
		n.Born = time.Now()
		s.Mail = append(s.Mail, n)
	}
}

// Send empties what waits to be sent. When it does not leave it tries again, more and more rarely: news of two days ago does not
// matter to anybody.
func (s *State) Send(ctx context.Context, m *Means, c *http.Client, text func(n News, lang string) string) (tried bool, err error) {
	s.Mail = slices.DeleteFunc(s.Mail, func(n News) bool { return m.Done(&n) || time.Since(n.Born) > 48*time.Hour })
	for i := range s.Mail {
		n := &s.Mail[i]
		if time.Now().Before(n.Next) {
			continue
		}
		tried = true
		if e := m.Tell(ctx, c, n, func(lang string) string { return text(*n, lang) }); e != nil {
			err = e
		}
		n.Next = time.Now().Add(min(sooner<<min(n.Took, 10), time.Hour))
		n.Took++
	}
	s.Mail = slices.DeleteFunc(s.Mail, func(n News) bool { return m.Done(&n) })
	return tried, err
}

// Order is what the server says to an eye, every time it hears from it.
type Order struct {
	Station string `json:"station"`
	Target
	Minutes int                          `json:"minutes"`
	Off     bool                         `json:"off"`    // somebody turned it off
	Rest    bool                         `json:"rest"`   // the station is off because its people want so
	Update  bool                         `json:"update"` // the program is not the one of the server
	Try     bool                         `json:"try"`    // somebody wants to see whether the messages arrive
	Mark    string                       `json:"mark"`   // of what follows, which is sent only when it changed
	Means   *Means                       `json:"means,omitempty"`
	Words   map[string]map[string]string `json:"words,omitempty"`
}

// Say finds a word among those of the order.
func (o *Order) Say(lang, id string) string {
	if s := o.Words[lang][id]; s != "" || o.Means == nil {
		return s
	}
	return o.Words[o.Means.Lang][id]
}

// Report is what an eye says of itself.
type Report struct {
	Version string    `json:"version"`
	System  string    `json:"system"`
	Mark    string    `json:"mark"`
	What    string    `json:"what"`
	Code    int       `json:"code"`
	From    time.Time `json:"from"`
	Told    string    `json:"told"`
	Until   time.Time `json:"until"`
	Deaf    bool      `json:"deaf"`
	Looked  bool      `json:"looked"`
	Error   string    `json:"error"` // why a message did not leave
	Own     string    `json:"own"`   // what it made up the first time: from then on, its key is good only together with this
}
