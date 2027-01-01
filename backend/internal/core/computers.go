package core

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"openregia/internal/flv"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
	"openregia/internal/video"
)

// A computer of whoever makes the radio can draw and encode the live videos: see video/far.go. Here is who may do it.

// Programs is where the image keeps the program for the computers, one for each system.
var Programs = "/app/programs"

// ComputerSystems are the systems there is a program for.
var ComputerSystems = []string{"windows-amd64", "darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"}

// ComputerProgram is the file of the program for a system. It is compressed with gzip.
func ComputerProgram(system string) (string, bool) {
	if !slices.Contains(ComputerSystems, system) {
		return "", false
	}
	p := filepath.Join(Programs, "openregia-video-"+system+".gz")
	_, err := os.Stat(p)
	return p, err == nil
}

// NewComputerKey gives a computer a new key: whoever has the old one cannot come in any more.
func NewComputerKey(c *model.Computer) {
	c.Key = Token(24)
	c.KeyHash = HashToken(c.Key)
}

// ComputerBy finds a computer by its key.
func (a *App) ComputerBy(key string) (*model.Computer, bool) {
	var c model.Computer
	if len(key) < 20 || a.DB.Where("key_hash = ?", HashToken(key)).First(&c).Error != nil || vault.Locked(c.Key) {
		return nil, false
	}
	return &c, true
}

// The texts of the program. They travel with the welcome, so it speaks the language of the server.
var computerTexts = i18n.Keys("pc_ready", "pc_waiting", "pc_makes", "pc_stops", "pc_failed", "pc_lost", "pc_off", "pc_another_one", "pc_keep_open", "pc_at_login", "pc_at_login_yes", "pc_at_login_no")

// ErrComputerOff says that the station does not want this computer now.
var ErrComputerOff = errors.New("off")

// ServeComputer gives the videos of its station to a computer until it goes away.
func (a *App) ServeComputer(ctx context.Context, c *model.Computer, p video.Pipe, hello video.FarHello) error {
	e := a.Engine(c.StationID)
	if e == nil || !c.IsEnabled || a.Passive() {
		return ErrComputerOff
	}
	now := time.Now()
	c.System, c.Card, c.Codec, c.SeenAt = Clip(OneLine(hello.System), 40), Clip(OneLine(hello.Card), 80), Clip(OneLine(hello.Codec), 40), &now
	if err := a.DB.Select("system", "card", "codec", "seen_at").Save(c).Error; err != nil {
		return err
	}
	hello.Name, hello.ID, hello.Limit = c.Name, c.ID, c.Upload*1000
	maps.DeleteFunc(hello.Newer, func(codec, _ string) bool { return flv.FourCC[codec] == "" })
	err := e.videoEngine().Serve(ctx, p, hello)
	a.DB.Model(c).Update("seen_at", time.Now())
	return err
}

// ComputerTexts are the words of the program in the language of the server.
func (a *App) ComputerTexts() map[string]string {
	out := map[string]string{}
	for _, k := range computerTexts {
		out[k] = a.T(k)
	}
	return out
}

// ComputersChanged is for after somebody changed or removed one.
func (e *Engine) ComputersChanged(id uint, gone bool) {
	v := e.video.Load()
	if v == nil {
		return
	}
	if f := v.Helper(); f != nil && f.ID == id {
		var c model.Computer
		if gone || e.app.DB.First(&c, id).Error != nil || !c.IsEnabled || c.Name != f.Name || c.Upload*1000 != f.Limit {
			f.Dismiss() // with a new name or another limit it comes back in a moment
		}
	}
	e.SyncVideo()
}

// ShowComputers adds what each one is doing.
func (a *App) ShowComputers(station uint, list []*model.Computer) {
	e := a.Engine(station)
	if e == nil {
		return
	}
	v := e.video.Load()
	if v == nil {
		return
	}
	f := v.Helper()
	if f == nil {
		return
	}
	for _, c := range list {
		if c.ID != f.ID {
			continue
		}
		c.Online, c.Up, c.Down, c.Makes, c.Newer = true, f.Got.Read().Kbps, f.Sent.Read().Kbps, []string{}, f.Codecs()
		for _, x := range v.Encoders() {
			if x.By != "" {
				c.Works++
				name := strconv.Itoa(min(x.Quality.Size.W, x.Quality.Size.H)) + "p" + strconv.Itoa(x.Quality.FPS())
				if x.Quality.Codec != "" {
					name += " " + flv.Names[x.Quality.Codec]
				}
				c.Makes = append(c.Makes, name)
			}
		}
	}
}

// videoEngine is there from the first time somebody needs it.
func (e *Engine) videoEngine() *video.Engine {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	return e.withVideo()
}

// Helper is the computer that is connected, if there is one.
func (e *Engine) Helper() *video.Far {
	if e == nil {
		return nil
	}
	if v := e.video.Load(); v != nil {
		return v.Helper()
	}
	return nil
}
