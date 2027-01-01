package core

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// The joints between the tracks of a day that has to come, one after the other. They are played by the same engine as the station,
// with its crossfade and its character, and only when somebody asks. What people fix holds from then on: for those two tracks when
// they meet, or for each of them whatever comes next.

const (
	jointAround = 8.0  // seconds to hear before the joint, and after it
	jointLead   = 10.0 // and some more that nobody hears: the processing gets used to the level of the music
	jointsMost  = 60   // in one list
	jointsKept  = 200  // files, before the oldest go
	jointLonger = 30.0 // the longest overlap
)

// Joint is a track that goes into another one.
type Joint struct {
	At    time.Time `json:"at"`
	From  JointSide `json:"from"`
	To    JointSide `json:"to"`
	Long  float64   `json:"long"`  // how long they play together
	How   string    `json:"how"`   // usual, smart: as the crossfade of the station is set, beat, hand, apart: one after the other
	Fixed bool      `json:"fixed"` // somebody decided about these two
	Times int       `json:"times"` // these two meet in the time that was asked for
}

// JointSide is one of the two tracks.
type JointSide struct {
	MediaID uint    `json:"media_id"`
	Title   string  `json:"title"`
	Artist  string  `json:"artist"`
	Jingle  bool    `json:"jingle"`
	Length  float64 `json:"length"`
	In      float64 `json:"in"`
	Out     float64 `json:"out"`
}

// fixed are the joints that somebody decided about.
func (e *Engine) fixed() map[[2]uint]model.Passage {
	return e.joints.get(time.Hour, func() (map[[2]uint]model.Passage, error) {
		var l []model.Passage
		err := e.app.DB.Where("station_id = ?", e.id).Find(&l).Error
		out := make(map[[2]uint]model.Passage, len(l))
		for _, p := range l {
			out[[2]uint{p.FromID, p.ToID}] = p
		}
		return out, err
	})
}

// Joints lists those of a part of a day, as the dress rehearsal sees it: two tracks that meet again are there once. With jingles they
// count as tracks.
func (e *Engine) Joints(ctx context.Context, from, to time.Time, jingles bool) ([]Joint, error) {
	r, err := e.Rehearse(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := []Joint{}
	known := map[uint]*model.Media{}
	media := func(id uint) *model.Media {
		if known[id] == nil {
			var m model.Media
			if e.app.DB.First(&m, id).Error != nil {
				return nil
			}
			known[id] = &m
		}
		return known[id]
	}
	seen := map[[3]uint]int{}
	kind := func(x Rehearsed) bool { return x.MediaID != 0 && (x.Kind == "track" || jingles && x.Kind == "jingle") }
	for i := 1; i < len(r.Items); i++ {
		x, y := r.Items[i-1], r.Items[i]
		if !kind(x) || !kind(y) || x.Cut {
			continue
		}
		a, b := media(x.MediaID), media(y.MediaID)
		if a == nil || b == nil {
			continue
		}
		mix := x.list != nil && y.list != nil && x.Kind == "track" && y.Kind == "track" && x.list.Mix && y.list.Mix
		pair := [3]uint{a.ID, b.ID}
		if mix {
			pair[2] = 1
		}
		if n, ok := seen[pair]; ok {
			out[n].Times++
			continue
		}
		if len(out) == jointsMost {
			continue
		}
		seen[pair] = len(out)
		ja, jb, long := e.jointOf(a, b, [2]bool{x.Kind == "jingle", y.Kind == "jingle"}, e.planned(a, b, mix))
		j := Joint{At: y.At, From: sideOf(a, ja, x.Kind == "jingle"), To: sideOf(b, jb, y.Kind == "jingle"), Long: long, How: "usual", Times: 1}
		_, j.Fixed = e.fixed()[[2]uint{a.ID, b.ID}]
		switch {
		case ja.beat:
			j.How = "beat"
		case j.Fixed:
			j.How = "hand"
		case j.Long == 0:
			j.How = "apart"
		case e.st.Load().Broadcast.CrossfadeType == "smart":
			j.How = "smart"
		}
		out = append(out, j)
	}
	return out, nil
}

func sideOf(m *model.Media, j joint, jingle bool) JointSide {
	return JointSide{m.ID, m.Title, m.Artist, jingle, m.Length, j.in, j.out}
}

// planned is what planFor says of two tracks by themselves. nil: the crossfade of the station.
func (e *Engine) planned(a, b *model.Media, mix bool) *mixPlan {
	in, out := cues(a, e.st.Load().Broadcast)
	if p, ok := e.planFor(a, b, in, out, mix, e.overlap() > 0); ok {
		return &p
	}
	return nil
}

// jointOf works out the end of a track and the beginning of the next one, as annotate does for the queue, and how long they are
// together.
func (e *Engine) jointOf(a, b *model.Media, jingles [2]bool, p *mixPlan) (ja, jb joint, long float64) {
	c := e.st.Load().Broadcast
	ja.in, ja.out = cues(a, c)
	jb.in, jb.out = cues(b, c)
	if p != nil {
		ja.out, ja.long, ja.beat = p.out, &p.long, p.beat
		jb.in, jb.after, jb.beats = p.start, &p.long, p.beat
	}
	_, long = ja.sound(a, c, jingles[0])
	jb.before = long
	if p == nil && (jingles[1] || jb.out-jb.in < 15) { // what is short says how long it can be covered
		_, most := jb.sound(b, c, jingles[1])
		long = min(long, most)
	}
	if e.overlap() == 0 {
		long = 0
	}
	return
}

// CheckPassage tells whether two tracks can go one into the other like this.
func (e *Engine) CheckPassage(p *model.Passage) (a, b *model.Media, err error) {
	x, y, err := e.two(p.FromID, p.ToID)
	if err != nil {
		return nil, nil, err
	}
	for _, v := range []float64{p.Out, p.In, p.Long} {
		if math.IsNaN(v) || v < 0 {
			return nil, nil, i18n.Err("invalid_data")
		}
	}
	in, _ := cues(x, e.st.Load().Broadcast)
	_, out := cues(y, e.st.Load().Broadcast)
	p.Out = min(p.Out, x.Length)
	if p.Out < in+2 || p.In > out-2 {
		return nil, nil, i18n.Err("leave_at_least_two_seconds_of_each_track")
	}
	if p.Long > jointLonger || p.Long > (p.Out-in)/2 || p.Long > (out-p.In)/2 {
		return nil, nil, i18n.Err("they_cannot_play_together_for_so_long")
	}
	return x, y, nil
}

// two reads a pair of tracks of the station.
func (e *Engine) two(from, to uint) (*model.Media, *model.Media, error) {
	var m [2]model.Media
	for i, id := range []uint{from, to} {
		if err := e.app.DB.Where("storage_id = ?", e.st.Load().MediaStorageID).First(&m[i], id).Error; err != nil {
			return nil, nil, err
		}
	}
	return &m[0], &m[1], nil
}

// everMeet changes two tracks so that the first one always ends like this, and the second always begins there, whatever they meet.
func everMeet(a, b *model.Media, p model.Passage) {
	next := max(p.Out-max(p.Long, 0.05), 0) // where the next one starts has to be before the end
	a.CueOut, a.StartNext, b.CueIn = &p.Out, &next, &p.In
}

// FixPassage keeps how a track goes into another one: when the two meet, or always.
func (e *Engine) FixPassage(db *gorm.DB, p model.Passage, always bool) error {
	a, b, err := e.CheckPassage(&p)
	if err != nil {
		return err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("station_id = ? AND from_id = ? AND to_id = ?", e.id, a.ID, b.ID).Delete(&model.Passage{}).Error; err != nil {
			return err
		}
		if !always {
			return tx.Create(&model.Passage{StationID: e.id, FromID: a.ID, ToID: b.ID, Out: p.Out, In: p.In, Long: p.Long, CreatedAt: time.Now()}).Error
		}
		everMeet(a, b, p)
		if err := tx.Model(&model.Media{ID: a.ID}).Select("CueOut", "StartNext").Updates(a).Error; err != nil {
			return err
		}
		return tx.Model(&model.Media{ID: b.ID}).Select("CueIn").Updates(b).Error
	})
	e.MarkDirty()
	return err
}

// FreePassage gives a joint back to the automatic choice.
func (e *Engine) FreePassage(db *gorm.DB, id uint) error {
	r := db.Where("station_id = ?", e.id).Delete(&model.Passage{}, id)
	if e.MarkDirty(); r.Error == nil && r.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return r.Error
}

// FixedJoint is one that somebody decided about, with the names of the two.
type FixedJoint struct {
	model.Passage
	FromTitle  string `json:"from_title"`
	FromArtist string `json:"from_artist"`
	ToTitle    string `json:"to_title"`
	ToArtist   string `json:"to_artist"`
}

func (e *Engine) FixedJoints() []FixedJoint {
	out := []FixedJoint{}
	e.app.DB.Raw(`SELECT p.*, a.title AS from_title, a.artist AS from_artist, b.title AS to_title, b.artist AS to_artist FROM passages p
		JOIN media a ON a.id = p.from_id JOIN media b ON b.id = p.to_id WHERE p.station_id = ? ORDER BY p.created_at DESC, p.id DESC LIMIT 500`, e.id).Scan(&out)
	return out
}

// hearing is one at a time: two engines together would take the processor from the station.
var hearing = make(chan struct{}, 1)

// JointAsk is a joint to listen to.
type JointAsk struct {
	From, To uint
	Jingles  [2]bool
	Mix      bool           // on the beat, if they can
	Try      *model.Passage // a choice that nobody has kept yet
	Always   bool           // and it would hold whatever they meet
}

// Hear makes the sound of a joint, or finds it already made. The file is an MP3, and the joint is jointAround seconds into it.
func (e *Engine) Hear(ctx context.Context, h JointAsk) (string, error) {
	a, b, err := e.two(h.From, h.To)
	if err != nil {
		return "", err
	}
	var plan *mixPlan
	if h.Try == nil {
		plan = e.planned(a, b, h.Mix)
	} else {
		p := *h.Try
		p.FromID, p.ToID = h.From, h.To
		if _, _, err := e.CheckPassage(&p); err != nil {
			return "", err
		}
		if h.Always {
			everMeet(a, b, p)
		} else {
			plan = &mixPlan{next: b.ID, out: p.Out, long: p.Long, start: p.In}
			if e.overlap() == 0 {
				plan.long = 0
			}
		}
	}
	c, jingles := e.st.Load().Broadcast, h.Jingles
	ja, jb, long := e.jointOf(a, b, jingles, plan)
	// Only the end of one and the beginning of the other.
	lead := 0.0
	if c.Processing != "" && c.Processing != "none" {
		lead = jointLead
	}
	ma, _ := ja.sound(a, c, jingles[0])
	mb, _ := jb.sound(b, c, jingles[1])
	begin := max(ja.in, ja.out-long-jointAround-lead)
	end := min(jb.out, jb.in+long+jointAround+c.CrossfadeSeconds)
	trim := max(ja.out-long-jointAround-begin, 0)
	title := func(x *model.Media, jingle bool) [][2]string {
		meta := [][2]string{{"title", x.Title}}
		if jingle {
			meta = append(meta, [2]string{"openregia_jingle", "1"})
		}
		return meta
	}
	tracks := [2][][2]string{append(title(a, jingles[0]), put(ma, "liq_cue_in", begin)...), append(title(b, jingles[1]), put(mb, "liq_cue_out", end)...)}
	key := HashToken(fmt.Sprint(tracks, a.UniqueID, a.Mtime, a.Size, b.UniqueID, b.Mtime, b.Size, c.CrossfadeType, c.CrossfadeSeconds, c.Processing, c.StereoToolPreset, trim))[:24]
	dir := e.app.Path("tmp", "joints")
	file := filepath.Join(dir, utoa(e.id)+"-"+key+atRate(stream.Hz(c.SampleRate))+".mp3")
	if _, err := os.Stat(file); err == nil {
		now := time.Now()
		_ = os.Chtimes(file, now, now)
		return file, nil
	}
	ctx, cancel := context.WithTimeout(audio.Behind(ctx), 90*time.Second)
	defer cancel()
	d, err := e.app.Driver(a.StorageID)
	if err != nil {
		return "", err
	}
	var uris []string
	for i, m := range []*model.Media{a, b} {
		f, err := fetch(d, m.Path, 40*time.Second)
		if err != nil {
			return "", i18n.Err("the_track_name_cannot_be_read", "name", m.Title)
		}
		uris = append(uris, liq.Annotate(tracks[i], f))
	}
	select {
	case hearing <- struct{}{}:
		defer func() { <-hearing }()
	case <-ctx.Done(): // whoever asked has gone on to something else
		return "", ctx.Err()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(dir, "w")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	script, wav := filepath.Join(work, "joint.liq"), filepath.Join(work, "joint.wav")
	if err := os.WriteFile(script, []byte(liq.Passages(c, []liq.Passage{{Tracks: uris, File: wav}})), 0o600); err != nil {
		return "", err
	}
	cmd := audio.Command(ctx, "liquidsoap", script)
	cmd.Dir = work
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	said, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	mp3 := filepath.Join(work, "joint.mp3")
	if err == nil {
		cmd = audio.Command(ctx, "ffmpeg", "-nostdin", "-v", "error", "-ss", strconv.FormatFloat(trim, 'f', 3, 64), "-i", wav, "-t", strconv.FormatFloat(2*jointAround+long, 'f', 3, 64), "-c:a", "libmp3lame", "-b:a", "160k", mp3)
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		said, err = cmd.CombinedOutput()
	}
	if err != nil {
		slog.Warn("a joint could not be made", "station", e.id, "err", err, "said", complaint(said))
		return "", i18n.Err("this_joint_could_not_be_made")
	}
	if err := os.Rename(mp3, file); err != nil {
		return "", err
	}
	tidyJoints(dir)
	return file, nil
}

// put replaces a value, or adds it.
func put(meta [][2]string, key string, v float64) [][2]string {
	s := strconv.FormatFloat(v, 'f', 3, 64)
	for i := range meta {
		if meta[i][0] == key {
			meta[i][1] = s
			return meta
		}
	}
	return append(meta, [2]string{key, s})
}

// tidyJoints leaves the files of the last day, and not too many of them.
func tidyJoints(dir string) {
	type file struct {
		name string
		at   time.Time
	}
	var files []file
	l, _ := os.ReadDir(dir)
	for _, f := range l {
		if i, err := f.Info(); err == nil && !f.IsDir() {
			files = append(files, file{f.Name(), i.ModTime()})
		}
	}
	slices.SortFunc(files, func(a, b file) int { return b.at.Compare(a.at) })
	for i, f := range files {
		if i >= jointsKept || time.Since(f.at) > 24*time.Hour {
			_ = os.Remove(filepath.Join(dir, f.name))
		}
	}
}
