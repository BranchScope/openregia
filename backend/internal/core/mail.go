package core

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

func (a *App) MailReady() bool { s := a.Settings(); return s.SMTPHost != "" && s.SMTPFrom != "" }

func (a *App) SendMail(to []string, subject, body string) error {
	s := a.Settings()
	if !a.MailReady() {
		return errors.New("Configura prima il server email nelle impostazioni di sistema")
	}
	var rcpt []string
	for _, t := range to {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		ad, err := mail.ParseAddress(t)
		if err != nil {
			return fmt.Errorf("Indirizzo email non valido: %s", t)
		}
		rcpt = append(rcpt, ad.Address)
	}
	if len(rcpt) == 0 {
		return errors.New("Nessun destinatario")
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
		return errors.New("Server email non raggiungibile. " + Explain(err))
	}
	_ = c.SetDeadline(time.Now().Add(45 * time.Second))
	cl, err := smtp.NewClient(c, s.SMTPHost)
	if err != nil {
		return err
	}
	defer cl.Close()
	if s.SMTPSecure && s.SMTPPort != 465 {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return errors.New("Il server email non supporta la connessione cifrata")
		}
		if err := cl.StartTLS(tc); err != nil {
			return err
		}
	}
	if s.SMTPUser != "" {
		if err := cl.Auth(smtp.PlainAuth("", s.SMTPUser, s.SMTPPassword, s.SMTPHost)); err != nil {
			return fmt.Errorf("Accesso al server email rifiutato: %w", err)
		}
	}
	if err := cl.Mail(s.SMTPFrom); err != nil {
		return err
	}
	for _, r := range rcpt {
		if err := cl.Rcpt(r); err != nil {
			return err
		}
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
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	b := &strings.Builder{}
	fmt.Fprintf(b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@openregia>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n",
		from, strings.Join(rcpt, ", "), mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)), time.Now().Format(time.RFC1123Z), Token(12))
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	if _, err := w.Write([]byte(b.String())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
