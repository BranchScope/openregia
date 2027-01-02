package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The fire drill. Next to the radio, a second OpenRegia is started with a small copy of a station: its settings, its qualities and
// a piece of a few of its tracks. There the disk fills up, the database stops, the storage does not answer and the audio engine
// dies, while somebody pretends to listen. Then it all goes away, and a page says what happened.
//
// Nothing of it can reach the radio, and not because it is careful. The copy has a database of its own, with a user who can do
// nothing else; a folder of its own; addresses inside this computer that nobody else knows; and it is never told where the real ones
// are. What breaks is not the disk, the database or the line: it is a limit on the programs of the copy, and a door between them
// and the database and the storage. If the drill dies halfway the kernel kills its programs, and the next start sweeps the rest.

const (
	drillsRow    = "fire_drills"
	drillsKept   = 5
	drillMost    = 25 * time.Minute
	drillMemory  = 600 << 20 // that must be free: a second engine and a second program
	drillTracks  = 8
	drillPiece   = 20 // seconds of each track: in a break of a minute, three have to start
	drillCommand = "fire-drill"
)

// Drill is how it went.
type Drill struct {
	At      time.Time   `json:"at"`
	Seconds int         `json:"seconds"`
	Station string      `json:"station"`
	People  int         `json:"people"` // who pretended to listen
	Scale   float64     `json:"scale"`  // how much longer the real tracks are than the pieces: so is a break, for who listens
	Parts   []DrillPart `json:"parts"`
}

// DrillPart is one thing that broke.
type DrillPart struct {
	Kind    string  `json:"kind"`    // engine, database, disk, storage
	Skipped bool    `json:"skipped"` // storage: the music is on the disk of the server
	Seconds float64 `json:"seconds"` // how long it was broken
	Quiet   float64 `json:"quiet"`   // seconds of silence, for who heard the most
	Left    int     `json:"left"`    // listeners whose connection was closed
	Tracks  int     `json:"tracks"`  // that began meanwhile
	Lost    int     `json:"lost"`    // of those, the ones that the history does not have
	Back    float64 `json:"back"`    // seconds from the end of the break until all was well. Negative: it was not
}

// DrillWork is how far it has gone.
type DrillWork struct {
	Step  string `json:"step"` // copying, starting, one of the kinds, stopped
	Error string `json:"error"`
}

type drillOrders struct {
	Dir      string        `json:"dir"`
	Database string        `json:"database"` // of the copy, straight
	Station  model.Station `json:"station"`
	Mounts   []model.Mount `json:"mounts"`
	Remote   bool          `json:"remote"` // its music is not on this computer
}

type drillLine struct {
	Work *DrillWork `json:"work,omitempty"`
	Part *DrillPart `json:"part,omitempty"`
}

// Drills are the last ones, the newest first.
func (a *App) Drills() []Drill {
	out := []Drill{}
	var row model.SettingRow
	if a.DB.Where("key = ?", drillsRow).Limit(1).Find(&row).RowsAffected > 0 {
		_ = json.Unmarshal(row.Value, &out)
	}
	return out
}

// DrillWork tells how it is going. nil: there is none.
func (a *App) DrillWork() *DrillWork { return a.drilling.Load() }

func (a *App) drillDir() string { return a.Path("tmp", "drill") } // what is in tmp goes away at every start

// StartDrill begins one, with a copy of this station.
func (a *App) StartDrill(station uint) error {
	e := a.Engine(station)
	if e.Station().ID == 0 {
		return i18n.Err("station_not_found")
	}
	if m, err := mem.VirtualMemory(); err == nil && m.Available < drillMemory {
		return i18n.Err("the_fire_drill_needs_n_mb_of_memory", "need", drillMemory>>20, "free", m.Available>>20)
	}
	if !a.HasRoom(trialRoom) {
		return i18n.Err("the_fire_drill_needs_n_gb", "need", gb(trialRoom+backupRoom), "free", gb(a.freeDisk()))
	}
	ctx, leave, err := a.apart.begin(a, "drill", drillMost)
	if err != nil {
		return err
	}
	a.drilling.Store(&DrillWork{Step: "copying"})
	go func() {
		defer leave()
		d, err := a.runDrill(ctx, e)
		if why := context.Cause(ctx); why != nil {
			err = why
		}
		if err == nil {
			before := a.Drills()
			err = putRow(a.DB, drillsRow, append([]Drill{*d}, before[:min(len(before), drillsKept-1)]...))
		}
		if err != nil {
			slog.Info("the fire drill was stopped", "why", err)
			a.drilling.Store(&DrillWork{Step: "stopped", Error: Explain(err)})
			return
		}
		a.drilling.Store(nil)
	}()
	return nil
}

func (a *App) runDrill(ctx context.Context, e *Engine) (*Drill, error) {
	real := e.Station()
	d := &Drill{At: time.Now(), Station: real.Name, People: drillPeople, Parts: []DrillPart{}}
	dir := a.drillDir()
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("the folder of the fire drill is still there: it goes at the next start", "err", err)
		}
		_ = os.RemoveAll(filepath.Join(quickRoot, quickName(filepath.Join(dir, "data"))))
	}()
	if err := os.MkdirAll(filepath.Join(dir, "music"), 0o700); err != nil {
		return nil, err
	}
	length, err := a.drillMusic(ctx, &real, filepath.Join(dir, "music"))
	if err != nil {
		return nil, err
	}
	d.Scale = max(1, length/drillPiece)
	o := drillOrders{Dir: dir, Station: drillStation(&real), Mounts: drillMounts(e.Mounts())}
	var l model.StorageLocation
	if err := a.DB.WithContext(ctx).First(&l, real.MediaStorageID).Error; err != nil {
		return nil, err
	}
	o.Remote = l.Adapter != "" && l.Adapter != "local"
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if e := a.dropThrowaway(ctx); e != nil {
			slog.Warn("the database of the fire drill is still there: it goes at the next start", "err", e)
		}
	}()
	if o.Database, err = a.makeThrowaway(ctx, 20); err != nil {
		return nil, err
	}
	orders, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	err = runApart(ctx, drillCommand, bytes.NewReader(orders), func(b []byte) {
		var x drillLine
		if json.Unmarshal(b, &x) != nil {
			return
		}
		if x.Work != nil {
			a.drilling.Store(x.Work)
		}
		if x.Part != nil {
			d.Parts = append(d.Parts, *x.Part)
		}
	})
	d.Seconds = int(time.Since(d.At).Seconds())
	return d, err
}

// drillMusic cuts a piece from the middle of a few tracks, and tells how long the whole ones are on average. The library is only read.
func (a *App) drillMusic(ctx context.Context, st *model.Station, to string) (length float64, err error) {
	var l []model.Media
	if err := a.DB.WithContext(ctx).Where("storage_id = ? AND length > ? AND path NOT LIKE ?", st.MediaStorageID, drillPiece+10, PreparedDir+"/%").Order("random()").Limit(drillTracks * 2).Find(&l).Error; err != nil {
		return 0, err
	}
	d, err := a.Driver(st.MediaStorageID)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range l {
		if n == drillTracks {
			break
		}
		f, err := d.Local(l[i].Path)
		if err != nil {
			continue
		}
		one, cancel := context.WithTimeout(ctx, time.Minute)
		out, err := exec.CommandContext(one, "nice", append(append([]string{"-n", "19", "ffmpeg", "-y", "-v", "error", "-ss", fmt.Sprintf("%.1f", (l[i].Length-drillPiece)/2)}, audio.In(f)...),
			"-t", fmt.Sprint(drillPiece), "-map", "0:a:0", "-map_metadata", "-1", "-ac", "2", "-ar", "44100", "-b:a", "192k", filepath.Join(to, fmt.Sprintf("%02d.mp3", n+1)))...).CombinedOutput()
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return 0, context.Cause(ctx)
			}
			slog.Warn("a track was left out of the fire drill", "media", l[i].ID, "err", err, "said", Clip(string(out), 300))
			continue
		}
		n++
		length += l[i].Length
	}
	if n < 3 {
		return 0, i18n.Err("the_fire_drill_needs_some_music")
	}
	return length / float64(n), nil
}

// drillStation is what the copy has of a station: how it sounds. Not who it belongs to, what it is connected to, or its secrets.
func drillStation(st *model.Station) model.Station {
	b := withoutCode(st.Broadcast)
	b.StereoToolLibrary, b.StereoToolPreset, b.StereoToolKey = "", "", ""
	if b.Processing == "stereotool" {
		b.Processing = "none"
	}
	b.SleepMinutes, b.EncodeOnDemand, b.SafetyJingle = 0, false, 0
	return model.Station{Name: "Fire drill", ShortName: "drill", IsEnabled: true, Timezone: cmp.Or(st.Timezone, "UTC"), HistoryItems: 5, Broadcast: b}
}

// drillMounts are the address that people use and the lightest one: more would only cost more.
func drillMounts(l []model.Mount) []model.Mount {
	var out []model.Mount
	for _, m := range l {
		if m.RelayURL == "" && (len(out) == 0 || m.Bitrate < out[len(out)-1].Bitrate && m.Format != "flac") {
			out = append(out[:min(len(out), 1)], model.Mount{Name: fmt.Sprintf("m%d", m.ID), Format: m.Format, Bitrate: m.Bitrate, IsVisible: true, IsDefault: len(out) == 0})
		}
	}
	if len(out) == 0 {
		out = []model.Mount{{Name: "m1", Format: "mp3", Bitrate: 128, IsDefault: true, IsVisible: true}}
	}
	return out
}
