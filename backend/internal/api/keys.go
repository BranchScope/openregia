package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"openregia/internal/core"
	"openregia/internal/i18n"
)

// keyRoutes: the key that seals the secrets, and the ways back when it gets lost. Who holds them opens every backup, so
// each action that shows or changes one asks for the password of the account again.
func (s *Server) keyRoutes() {
	s.handle("GET", "/api/keys", "super", "the_key_of_the_secrets", func(c *Ctx) error { return c.JSON(c.App.KeyState()) })
	s.handle("POST", "/api/keys/code", "super", "make_a_recovery_code", s.itsMe(newCode))
	s.handle("PUT", "/api/keys/password", "super", "choose_the_backup_password", s.itsMe(backupPassword))
	s.handle("POST", "/api/keys/change", "super", "change_the_key", s.itsMe(changeKey))
	s.handle("POST", "/api/keys/file", "super", "download_the_key", s.itsMe(keyFile))
	s.handle("POST", "/api/keys/unlock", "super", "open_the_locked_secrets", s.unlockSecrets)
	s.handle("POST", "/api/keys/give-up", "super", "start_over_with_the_locked_secrets", s.itsMe(giveUp))
}

type keyRequest struct {
	Password string `json:"password"` // of the account
	New      string `json:"new"`      // of the backups
}

// itsMe lets an action pass only after the password of the account, and never with an API key.
func (s *Server) itsMe(h func(*Ctx, *keyRequest) error) Handler {
	return func(c *Ctx) error {
		if err := signedIn(c); err != nil {
			return err
		}
		if err := writable(c); err != nil {
			return err
		}
		var in keyRequest
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.mayGuess(c) {
			return errSlow
		}
		if !core.CheckPassword(c.User.PasswordHash, in.Password) {
			return bad("the_password_isnt_right")
		}
		c.W.Header().Set("Cache-Control", "no-store")
		return h(c, &in)
	}
}

// writable: a standby server has the key of the main one, and works on it there.
func writable(c *Ctx) error {
	if c.App.StandbyState() != nil {
		return &Error{409, i18n.Err("do_this_on_the_main_server"), ""}
	}
	return nil
}

func newCode(c *Ctx, _ *keyRequest) error {
	code, err := c.App.NewRecoveryCode()
	if err != nil {
		return err
	}
	c.Audit("create", "recovery_code", "", "", nil)
	return c.JSON(map[string]string{"code": code})
}

const minBackupPassword = 12

func backupPassword(c *Ctx, in *keyRequest) error {
	if in.New != "" {
		if utf8.RuneCountInString(in.New) < minBackupPassword {
			return bad("the_backup_password_needs_n_characters", "n", minBackupPassword)
		}
		if in.New == in.Password {
			return bad("the_backup_password_must_be_different")
		}
		if strings.TrimSpace(in.New) != in.New || strings.Count(in.New, in.New[:1]) == len(in.New) {
			return bad("the_backup_password_is_too_simple")
		}
	}
	if err := c.App.SetBackupPassword(in.New); err != nil {
		return &Error{400, err, ""}
	}
	c.Audit("update", "backup_password", "", "", map[string]any{"set": in.New != ""})
	return c.OK()
}

func changeKey(c *Ctx, _ *keyRequest) error {
	code, err := c.App.ChangeKey()
	if err != nil {
		return err
	}
	c.Audit("update", "secrets_key", "", "", nil)
	return c.JSON(map[string]string{"code": code})
}

func keyFile(c *Ctx, _ *keyRequest) error {
	c.Audit("action", "secrets_key", "", i18n.Note("downloaded"), nil)
	h := c.W.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="openregia.key"`)
	c.W.WriteHeader(http.StatusOK)
	_, err := c.W.Write(c.App.KeyFile())
	return err
}

func (s *Server) unlockSecrets(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	if err := writable(c); err != nil {
		return err
	}
	var in struct{ Secret string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.mayGuess(c) {
		return errSlow
	}
	if err := c.App.Unlock(in.Secret); err != nil {
		return &Error{400, err, ""}
	}
	c.Audit("action", "secrets_key", "", i18n.Note("unlocked"), nil)
	return c.JSON(c.App.KeyState())
}

func giveUp(c *Ctx, _ *keyRequest) error {
	if err := c.App.GiveUp(); err != nil {
		return err
	}
	c.Audit("delete", "secrets_key", "", i18n.Note("locked_secrets"), nil)
	return c.OK()
}
