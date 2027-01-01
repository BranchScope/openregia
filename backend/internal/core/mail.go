package core

import (
	"cmp"
	"errors"

	"openregia/internal/i18n"
	"openregia/internal/letter"
	"openregia/internal/vault"
)

func (a *App) MailReady() bool { s := a.Settings(); return s.SMTPHost != "" && s.SMTPFrom != "" }

func (a *App) mailServer() letter.Server {
	s := a.Settings()
	return letter.Server{Host: s.SMTPHost, Port: s.SMTPPort, Secure: s.SMTPSecure, User: s.SMTPUser, Password: s.SMTPPassword, From: s.SMTPFrom, Name: cmp.Or(s.SMTPFromName, s.InstanceName), Me: s.HTTPSDomain}
}

func (a *App) SendMail(to []string, subject, body string) error {
	return a.SendPage(to, subject, body, "")
}

// SendPage sends a mail as text and, for the programs that show it, as a page too.
func (a *App) SendPage(to []string, subject, body, page string, more ...letter.Extra) error {
	if !a.MailReady() {
		return i18n.Err("first_set_up_the_email_server")
	}
	s := a.mailServer()
	if vault.Locked(s.Password) {
		return i18n.Err("a_key_is_locked")
	}
	err := s.Send(to, subject, body, page, more...)
	if errors.As(err, new(letter.Down)) {
		return i18n.Err("the_email_server_cant_be_reached", "error", Explain(err))
	}
	if errors.As(err, new(letter.Partly)) {
		return arrived{errors.Unwrap(err)}
	}
	return err
}
