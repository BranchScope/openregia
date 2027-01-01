package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/coder/websocket"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
)

// The sound set by ear: see core/tryout.go.

func earStarts(c *Ctx) error {
	return c.JSON(map[string]any{"starts": liq.EarStarts, "bands": liq.EarHz, "split": liq.EarSplit})
}

// earMsg is what the page says: first a trial, then what changes in it.
type earMsg struct {
	Type string `json:"type"` // change, play
	core.EarTrial
}

func checkTrial(t *core.EarTrial) error {
	if !oneOf(t.Sound, "", "plain", "ear") {
		return bad("invalid_audio_setting")
	}
	t.Ear.Kept()
	return nil
}

// tryEar plays music to one person. A binary message is a piece of sound, before and after: see core.Tryout.Next.
func tryEar(c *Ctx) error {
	if !core.CanStation(c.User, c.Station.ID, "profile") && !core.CanStation(c.User, c.Station.ID, "mounts") {
		return errDenied
	}
	ws, err := websocket.Accept(c.W, c.R, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return nil
	}
	defer ws.CloseNow()
	ws.SetReadLimit(16 << 10)
	ctx, cancel := context.WithCancel(c.R.Context())
	defer cancel()
	refuse := func(err error) error {
		_ = tell(ctx, ws, map[string]string{"type": "error", "message": i18n.Error(c.Lang(), err)})
		ws.Close(websocket.StatusPolicyViolation, "")
		return nil
	}
	rctx, done := context.WithTimeout(ctx, 15*time.Second)
	_, b, err := ws.Read(rctx)
	done()
	var m earMsg
	if err != nil || json.Unmarshal(b, &m) != nil {
		return nil
	}
	if err := checkTrial(&m.EarTrial); err != nil {
		return refuse(err)
	}
	if m.Media > 0 && c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&model.Media{}, m.Media).Error != nil {
		return refuse(errNotFound)
	}
	x, err := c.App.Engine(c.Station.ID).Try(ctx, c.User.ID, m.EarTrial)
	if err != nil {
		return refuse(err)
	}
	defer x.Close()
	go func() {
		defer cancel()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var m earMsg
			if json.Unmarshal(b, &m) != nil || checkTrial(&m.EarTrial) != nil {
				continue
			}
			switch m.Type {
			case "change":
				_ = x.Change(m.EarTrial)
			case "play":
				_ = x.Play(m.Media)
			}
		}
	}()
	// What is on the way waits here for two seconds at most: what one hears must follow the hand that moves a slider.
	sound, over := make(chan []byte, 25), make(chan error, 1)
	go func() {
		defer cancel()
		for lost := 0; ; {
			b, err := x.Next()
			if err != nil {
				over <- err
				return
			}
			select {
			case sound <- b:
				lost = 0
			default:
				if lost++; lost > 50 {
					over <- i18n.Err("your_connection_is_too_slow_to_hear_a_sound")
					return
				}
			}
		}
	}()
	for n := 0; ; n++ {
		select {
		case b := <-sound:
			wctx, done := context.WithTimeout(ctx, 10*time.Second)
			err := ws.Write(wctx, websocket.MessageBinary, b)
			done()
			if err != nil {
				return nil
			}
			if n%3 == 0 && tell(ctx, ws, struct {
				Type string `json:"type"`
				core.TryState
			}{"state", x.State()}) != nil {
				return nil
			}
		case <-ctx.Done():
			var said *i18n.Message
			select {
			case err := <-over:
				ctx = context.WithoutCancel(ctx)
				if !errors.As(err, &said) {
					err = i18n.Err("the_sound_stopped_try_again")
				}
				return refuse(err)
			default:
				return nil
			}
		}
	}
}
