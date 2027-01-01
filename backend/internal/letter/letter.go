// Package letter sends the mails. The server uses it, and so does the program that listens from outside when the server is off.
package letter

import (
	"cmp"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
)

// Server is the one that takes the mails.
type Server struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Secure   bool   `json:"secure"`
	User     string `json:"user"`
	Password string `json:"password"`
	From     string `json:"from"`
	Name     string `json:"name"` // of who writes
	Me       string `json:"me"`   // the domain of who writes, when it has one
}

// Down says that the mail server could not be reached.
type Down struct{ error }

func (d Down) Unwrap() error { return d.error }

// Partly says that the mail left, but not for everybody.
type Partly struct{ error }

func (p Partly) Unwrap() error { return p.error }

// Refused says that the server does not take mail for this address, and that the others have nothing to do with it.
type Refused struct {
	error
	Gone bool // the address does not exist
}

func (r Refused) Unwrap() error { return r.error }

// Extra is what some mails have more than the others.
type Extra struct {
	Name    string      // of who writes, in place of the usual one
	Headers [][2]string // plain ASCII
	Files   []File
}

type File struct {
	Name, Type string
	Data       []byte
}

// about tells what a refusal is about: this address, or who writes. Not every server says it with the numbers of RFC 3463:
// without them nobody is taken for gone.
func about(refusal, said error) error {
	var e *textproto.Error
	if !errors.As(refusal, &e) || slices.Contains([]int{421, 452, 503, 530}, e.Code) || strings.HasPrefix(e.Msg, "5.7.") || strings.HasPrefix(e.Msg, "4.7.") {
		return said
	}
	return Refused{said, e.Code >= 500 && (strings.HasPrefix(e.Msg, "5.1.") || strings.HasPrefix(e.Msg, "5.2.1"))}
}

// Send sends a mail as text and, for the programs that show it, as a page too.
func (s Server) Send(to []string, subject, body, page string, more ...Extra) error {
	var rcpt []string
	for _, t := range to {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		ad, err := mail.ParseAddress(t)
		if err != nil {
			return i18n.Err("invalid_email_address_address", "address", t)
		}
		rcpt = append(rcpt, ad.Address)
	}
	if len(rcpt) == 0 {
		return i18n.Err("no_recipient")
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	d := net.Dialer{Timeout: 15 * time.Second}
	tc := &tls.Config{ServerName: s.Host}
	var c net.Conn
	var err error
	if s.Secure && s.Port == 465 {
		c, err = tls.DialWithDialer(&d, "tcp", addr, tc)
	} else {
		c, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return Down{err}
	}
	_ = c.SetDeadline(time.Now().Add(45 * time.Second))
	cl, err := smtp.NewClient(c, s.Host)
	if err != nil {
		c.Close()
		return Down{err}
	}
	defer cl.Close()
	// Many servers refuse who introduces itself as "localhost", which is what happens when nothing is said.
	me := s.Me
	if _, host, ok := strings.Cut(s.From, "@"); me == "" && ok {
		me = host
	}
	if err := cl.Hello(cmp.Or(me, "localhost")); err != nil {
		return Down{err}
	}
	if s.Secure && s.Port != 465 {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return i18n.Err("the_email_server_doesnt_support_encrypted")
		}
		if err := cl.StartTLS(tc); err != nil {
			return err
		}
	}
	if s.User != "" {
		if err := cl.Auth(smtp.PlainAuth("", s.User, s.Password, s.Host)); err != nil {
			return i18n.Err("the_email_server_refused_the_sign", "error", err)
		}
	}
	if err := cl.Mail(s.From); err != nil {
		return err
	}
	var refused error
	some := rcpt[:0:0]
	for _, r := range rcpt { // one that no longer exists does not keep the mail from the others
		if err := cl.Rcpt(r); err == nil {
			some = append(some, r)
		} else if refused == nil {
			refused = about(err, i18n.Err("the_email_server_refused_address", "address", r, "error", err))
		}
	}
	if rcpt = some; len(rcpt) == 0 {
		return refused
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	for _, x := range more {
		s.Name = cmp.Or(x.Name, s.Name)
	}
	from := (&mail.Address{Name: s.Name, Address: s.From}).String()
	b := &strings.Builder{}
	fmt.Fprintf(b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nMIME-Version: 1.0\r\n",
		from, strings.Join(rcpt, ", "), mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)), time.Now().Format(time.RFC1123Z), rand.Text(), cmp.Or(me, "openregia"))
	var files []File
	for _, x := range more {
		for _, h := range x.Headers {
			fmt.Fprintf(b, "%s: %s\r\n", h[0], strings.NewReplacer("\r", "", "\n", "").Replace(h[1]))
		}
		files = append(files, x.Files...)
	}
	piece := func(head string, data []byte) {
		b.WriteString(head + "\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		enc := base64.StdEncoding.EncodeToString(data)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	part := func(kind, s string) { piece("Content-Type: text/"+kind+"; charset=utf-8", []byte(s)) }
	outer := rand.Text()
	if len(files) > 0 {
		fmt.Fprintf(b, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n--%s\r\n", outer, outer)
	}
	if page == "" {
		part("plain", body)
	} else {
		edge := rand.Text()
		fmt.Fprintf(b, "Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n--%s\r\n", edge, edge)
		part("plain", body)
		fmt.Fprintf(b, "--%s\r\n", edge)
		part("html", page)
		fmt.Fprintf(b, "--%s--\r\n", edge)
	}
	for i, f := range files {
		name := mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})
		fmt.Fprintf(b, "--%s\r\n", outer)
		piece("Content-Type: "+f.Type+"\r\nContent-Disposition: "+name, f.Data)
		if i == len(files)-1 {
			fmt.Fprintf(b, "--%s--\r\n", outer)
		}
	}
	if _, err := w.Write([]byte(b.String())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = cl.Quit() // it has taken the mail: how it says goodbye does not matter
	if refused != nil {
		return Partly{refused}
	}
	return nil
}
