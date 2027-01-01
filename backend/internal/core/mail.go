package core

import (
	"cmp"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/vault"
)

func (a *App) MailReady() bool { s := a.Settings(); return s.SMTPHost != "" && s.SMTPFrom != "" }

func (a *App) SendMail(to []string, subject, body string) error {
	return a.SendPage(to, subject, body, "")
}

// SendPage sends a mail as text and, for the programs that show it, as a page too.
func (a *App) SendPage(to []string, subject, body, page string) error {
	s := a.Settings()
	if !a.MailReady() {
		return i18n.Err("first_set_up_the_email_server")
	}
	if vault.Locked(s.SMTPPassword) {
		return i18n.Err("a_key_is_locked")
	}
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
	addr := net.JoinHostPort(s.SMTPHost, strconv.Itoa(s.SMTPPort))
	d := net.Dialer{Timeout: 15 * time.Second}
	tc := &tls.Config{ServerName: s.SMTPHost}
	var c net.Conn
	var err error
	if s.SMTPSecure && s.SMTPPort == 465 {
		c, err = tls.DialWithDialer(&d, "tcp", addr, tc)
	} else {
		c, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return i18n.Err("the_email_server_cant_be_reached", "error", Explain(err))
	}
	_ = c.SetDeadline(time.Now().Add(45 * time.Second))
	cl, err := smtp.NewClient(c, s.SMTPHost)
	if err != nil {
		c.Close()
		return i18n.Err("the_email_server_cant_be_reached", "error", Explain(err))
	}
	defer cl.Close()
	// Many servers refuse who introduces itself as "localhost", which is what happens when nothing is said.
	me := s.HTTPSDomain
	if _, host, ok := strings.Cut(s.SMTPFrom, "@"); me == "" && ok {
		me = host
	}
	if err := cl.Hello(cmp.Or(me, "localhost")); err != nil {
		return i18n.Err("the_email_server_cant_be_reached", "error", Explain(err))
	}
	if s.SMTPSecure && s.SMTPPort != 465 {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return i18n.Err("the_email_server_doesnt_support_encrypted")
		}
		if err := cl.StartTLS(tc); err != nil {
			return err
		}
	}
	if s.SMTPUser != "" {
		if err := cl.Auth(smtp.PlainAuth("", s.SMTPUser, s.SMTPPassword, s.SMTPHost)); err != nil {
			return i18n.Err("the_email_server_refused_the_sign", "error", err)
		}
	}
	if err := cl.Mail(s.SMTPFrom); err != nil {
		return err
	}
	var refused error
	some := rcpt[:0:0]
	for _, r := range rcpt { // one that no longer exists does not keep the mail from the others
		if err := cl.Rcpt(r); err == nil {
			some = append(some, r)
		} else if refused == nil {
			refused = i18n.Err("the_email_server_refused_address", "address", r, "error", err)
		}
	}
	if rcpt = some; len(rcpt) == 0 {
		return refused
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	name := s.SMTPFromName
	if name == "" {
		name = s.InstanceName
	}
	from := (&mail.Address{Name: name, Address: s.SMTPFrom}).String()
	b := &strings.Builder{}
	fmt.Fprintf(b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nMIME-Version: 1.0\r\n",
		from, strings.Join(rcpt, ", "), mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)), time.Now().Format(time.RFC1123Z), Token(12), cmp.Or(me, "openregia"))
	part := func(kind, s string) {
		fmt.Fprintf(b, "Content-Type: text/%s; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", kind)
		enc := base64.StdEncoding.EncodeToString([]byte(s))
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	if page == "" {
		part("plain", body)
	} else {
		edge := Token(18)
		fmt.Fprintf(b, "Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n--%s\r\n", edge, edge)
		part("plain", body)
		fmt.Fprintf(b, "--%s\r\n", edge)
		part("html", page)
		fmt.Fprintf(b, "--%s--\r\n", edge)
	}
	if _, err := w.Write([]byte(b.String())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = cl.Quit() // it has taken the mail: how it says goodbye does not matter
	if refused != nil {
		return arrived{refused}
	}
	return nil
}
