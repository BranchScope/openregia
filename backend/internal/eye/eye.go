// Package eye listens to a station from outside, as a listener would, and says when it is gone and when it is back. It runs on a
// computer of whoever makes the radio (cmd/video) and on another OpenRegia (core/eyes.go): what tells of a server that is off
// cannot be on that server.
package eye

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	Path   = "/api/eye"
	Header = "X-OpenRegia-Eye" // with the key of the eye
	// Agent is how it calls itself. The station does not count it among the listeners: see Meta.Unseen in stream.
	Agent = "OpenRegia-Eye/"
	// Longest is how long the station lets it listen at most, each time.
	Longest = 40 * time.Second
)

// Target is what to look at, as the listeners reach it.
type Target struct {
	Page   string `json:"page"` // none for a radio that is not made with OpenRegia
	Stream string `json:"stream"`
}

// What may be wrong.
const (
	Gone   = "gone"   // nobody answers
	Cert   = "cert"   // browsers refuse the certificate
	Stream = "stream" // it answers, but not with the sound
	Still  = "still"  // the stream opens, and nothing comes out of it
	Quiet  = "quiet"  // only silence
	Page   = "page"   // the sound is there, the page is not
	Line   = "line"   // it is this line that does not work: it says nothing of the station
)

// Seen is one look.
type Seen struct {
	At    time.Time
	What  string    // empty: all is well
	Code  int       // the answer of the server, when it is not the right one
	Until time.Time // when the certificate ends, and from when it is good
	From  time.Time
	Deaf  bool // it cannot tell the silence from the sound
}

// Lookout is who looks.
type Lookout struct {
	Client *http.Client
	Agent  string
	FFmpeg string
	Here   func(ctx context.Context) bool // whether the line of this side works
	Listen time.Duration                  // for how long
}

const listen = 8 * time.Second

// Look listens for a few seconds and opens the page.
func (l *Lookout) Look(ctx context.Context, t Target) (s Seen) {
	s = l.hear(ctx, t.Stream)
	if s.What == "" && t.Page != "" {
		p := l.open(ctx, t.Page)
		if s.What, s.Code = p.What, p.Code; s.Until.IsZero() || !p.Until.IsZero() && p.Until.Before(s.Until) {
			s.From, s.Until = p.From, p.Until
		}
		if s.What != "" && s.What != Cert {
			s.What = Page
		}
	}
	if (s.What == Gone || s.What == Still || s.What == Page && s.Code == 0) && l.Here != nil && !l.Here(ctx) {
		s.What = Line
	}
	l.Client.CloseIdleConnections() // the next time it comes in by the front door, like everybody
	s.At = time.Now().Round(0)      // the hour of the wall: the other clock stops while a computer sleeps
	return s
}

func (l *Lookout) get(ctx context.Context, address string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", l.Agent)
	return l.Client.Do(r)
}

func (s *Seen) certificate(c *tls.ConnectionState) {
	if c != nil && len(c.PeerCertificates) > 0 {
		s.From, s.Until = c.PeerCertificates[0].NotBefore, c.PeerCertificates[0].NotAfter
	}
}

// failed tells a certificate that is not good from a server that does not answer.
func failed(err error) string {
	if errors.As(err, new(*tls.CertificateVerificationError)) || errors.As(err, new(x509.UnknownAuthorityError)) || errors.As(err, new(x509.HostnameError)) || errors.As(err, new(x509.CertificateInvalidError)) {
		return Cert
	}
	return Gone
}

func (l *Lookout) hear(ctx context.Context, address string) (s Seen) {
	long := l.Listen
	if long == 0 {
		long = listen
	}
	ctx, done := context.WithTimeout(ctx, 15*time.Second+long)
	defer done()
	a, err := l.get(ctx, address)
	if err != nil {
		return Seen{What: failed(err)}
	}
	defer a.Body.Close()
	s.certificate(a.TLS)
	if kind := a.Header.Get("Content-Type"); a.StatusCode != http.StatusOK || strings.HasPrefix(kind, "text/") {
		s.What, s.Code = Stream, a.StatusCode
		return s
	}
	// Many servers send some seconds at once: what matters is that it goes on arriving.
	var b []byte
	start, last := time.Now(), time.Time{}
	stop := time.AfterFunc(long, func() { a.Body.Close() })
	defer stop.Stop()
	for piece := make([]byte, 16<<10); len(b) < 4<<20; {
		n, err := a.Body.Read(piece)
		if b = append(b, piece[:n]...); n > 0 {
			last = time.Now()
		}
		if err != nil {
			break
		}
	}
	if last.Sub(start) < long/2 {
		s.What = Still
		return s
	}
	silent, known := quiet(ctx, b, l.FFmpeg)
	if s.Deaf = !known; known && silent {
		s.What = Quiet
	}
	return s
}

func (l *Lookout) open(ctx context.Context, address string) (s Seen) {
	ctx, done := context.WithTimeout(ctx, 20*time.Second)
	defer done()
	a, err := l.get(ctx, address)
	if err != nil {
		return Seen{What: failed(err)}
	}
	defer a.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(a.Body, 1<<20))
	if s.certificate(a.TLS); a.StatusCode >= 400 {
		s.What, s.Code = Page, a.StatusCode
	}
	return s
}

// News is what there is to write to people.
type News struct {
	What string    `json:"what"` // one of those above, or:
	Code int       `json:"code"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Had  []string  `json:"had"` // who got it already
	Born time.Time `json:"born"`
	Next time.Time `json:"next"` // when to try again
	Took int       `json:"took"` // attempts
}

const (
	Began  = "began"
	Back   = "back"
	Ends   = "ends" // the certificate, soon
	Try    = "try"
	Missed = "missed" // the computer itself, for a day
)

// State is what it remembers from one look to the next, and from one day to the next.
type State struct {
	What string    `json:"what"` // what is wrong now
	Code int       `json:"code"`
	From time.Time `json:"from"`
	Told string    `json:"told"` // what people were told
	Ends time.Time `json:"ends"` // the certificate they were told of
	Last time.Time `json:"last"`
	Bad  int       `json:"bad"` // looks in a row
	Good int       `json:"good"`
	Mail []News    `json:"mail"` // still to be sent
}

const (
	often  = time.Minute
	sooner = 15 * time.Second // when something looks wrong
)

// Wait is how long until the next look.
func (s *State) Wait() time.Duration {
	if s.What != "" {
		return sooner
	}
	return often
}

// Forget is for when nobody should look: the station was turned off by its people.
func (s *State) Forget() { *s = State{Ends: s.Ends, Mail: s.Mail} }

// Add takes a look into account. One that goes wrong means nothing: a line loses a packet, a server starts again. There is news when
// all of them went wrong for the time that was chosen.
func (s *State) Add(x Seen, wait time.Duration) (out []News) {
	asleep := !s.Last.IsZero() && x.At.Sub(s.Last) > 5*time.Minute
	s.Last = x.At
	if !x.Until.IsZero() && !x.Until.Equal(s.Ends) && x.Until.Sub(x.At) < min(7*24*time.Hour, x.Until.Sub(x.From)/6) {
		s.Ends = x.Until
		out = append(out, News{What: Ends, To: x.Until})
	}
	calm := func() { s.What, s.Code, s.From, s.Told, s.Bad, s.Good = "", 0, time.Time{}, "", 0, 0 }
	if s.Told == "" && (asleep || x.What == Line) { // nobody knows what happened in the meantime
		calm()
	}
	switch {
	case x.What == Line:
		s.Good = 0
	case x.What == "":
		if s.Good++; s.Told == "" {
			calm()
		} else if s.Good >= 2 {
			out = append(out, News{What: Back, From: s.From, To: x.At})
			calm()
		}
	default:
		if s.Good = 0; s.What == "" {
			s.From = x.At
		}
		s.Bad++
		s.What, s.Code = x.What, x.Code
		if s.Told == "" && s.Bad >= 3 && x.At.Sub(s.From) >= wait || s.Told == Page && x.What != Page {
			s.Told = x.What
			out = append(out, News{What: x.What, Code: x.Code, From: s.From})
		}
	}
	return out
}
