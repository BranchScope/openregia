package core

import (
	"cmp"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/twin"
)

// The same recording, in the library more than once: with another name, in another format, louder. Whoever asks for it has every
// track listened to, once, in the background. From then on a track is compared with the others when it arrives.

const (
	DoublesOnce   = "once"   // the tracks there are now
	DoublesAlways = "always" // and those that will arrive
)

// Hunt is how the search is going.
type Hunt struct {
	Mode   string  `json:"mode"`
	Done   int64   `json:"done"`
	Total  int64   `json:"total"`
	Left   float64 `json:"left"` // seconds. 0: nobody knows yet
	Closed bool    `json:"-"`
}

var hunting syncState

// hunts remembers when a search began, to say how long it takes.
type hunt struct {
	since time.Time
	done  int64
}

const huntable = "storage_id = ? AND length > 0 AND path NOT LIKE '" + VoiceDir + "/%' AND path NOT LIKE 'Voci/%'"

func (a *App) printPath(m *model.Media) string { return a.Path("prints", m.UniqueID+".fp") }

func (a *App) HuntOf(storage uint) Hunt {
	var l model.StorageLocation
	a.DB.Select("id", "doubles").First(&l, storage)
	h := Hunt{Mode: l.Doubles}
	a.DB.Model(&model.Media{}).Where(huntable, storage).Count(&h.Total)
	a.DB.Model(&model.Media{}).Where(huntable, storage).Where("id IN (SELECT media_id FROM media_sounds)").Count(&h.Done)
	hunting.mu.Lock()
	defer hunting.mu.Unlock()
	if s, ok := a.hunts[storage]; ok && h.Done > s.done {
		h.Left = time.Since(s.since).Seconds() / float64(h.Done-s.done) * float64(h.Total-h.Done)
	}
	return h
}

// Doubles turns the search on or off. It returns at once.
func (a *App) Doubles(storage uint, mode string) error {
	if err := a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Update("doubles", mode).Error; err != nil || mode == "" {
		return err
	}
	go a.findDoubles(storage)
	return nil
}

// huntAgain goes on with a search that was waiting for the last tracks to be measured: somebody has just asked for it, and is looking.
func (a *App) huntAgain(storage uint) {
	if a.Jobs.Pending() > 0 {
		return
	}
	var n int64
	if a.DB.Model(&model.StorageLocation{}).Where("id = ? AND doubles = ?", storage, DoublesOnce).Count(&n); n > 0 {
		go a.inLine(func() { a.findDoubles(storage) })()
	}
}

// resumeDoubles goes on where the searches were left, and takes care of the tracks that have arrived since.
func (a *App) resumeDoubles() {
	defer caught("doubles")
	var ids []uint
	a.DB.Model(&model.StorageLocation{}).Where("doubles <> ''").Order("id").Pluck("id", &ids)
	for _, id := range ids {
		a.findDoubles(id)
	}
}

func (a *App) findDoubles(storage uint) {
	defer caught("doubles")
	if !hunting.lock(storage) {
		hunting.mu.Lock()
		if a.huntMore == nil {
			a.huntMore = map[uint]bool{}
		}
		a.huntMore[storage] = true // whoever is at it looks once more before going
		hunting.mu.Unlock()
		return
	}
	hunting.mu.Lock()
	if a.hunts == nil {
		a.hunts = map[uint]hunt{}
	}
	delete(a.hunts, storage)
	hunting.mu.Unlock()
	defer func() {
		hunting.mu.Lock()
		more := a.huntMore[storage]
		delete(hunting.busy, storage)
		delete(a.huntMore, storage)
		delete(a.hunts, storage)
		hunting.mu.Unlock()
		if more && a.ctx.Err() == nil {
			go a.findDoubles(storage)
		}
	}()
	mode := ""
	wanted := func() bool {
		mode = ""
		a.DB.Model(&model.StorageLocation{}).Where("id = ?", storage).Pluck("doubles", &mode)
		return mode != "" && a.ctx.Err() == nil
	}
	for last := uint(0); wanted(); {
		var ms []model.Media
		if err := a.DB.Omit("lyrics").Where(huntable, storage).Where("id > ? AND analyzed AND NOT EXISTS (SELECT 1 FROM media_sounds s WHERE s.media_id = media.id)", last).Order("id").Limit(500).Find(&ms).Error; err != nil {
			return
		}
		if len(ms) > 0 {
			h := a.HuntOf(storage)
			hunting.mu.Lock()
			if _, ok := a.hunts[storage]; !ok {
				a.hunts[storage] = hunt{time.Now(), h.Done}
			}
			hunting.mu.Unlock()
		}
		for i := range ms {
			if last = ms[i].ID; i%10 == 9 && !wanted() {
				return
			}
			if err := a.listenTo(&ms[i]); err != nil { // the storage does not answer: it is for another time
				slog.Warn("search for doubles", "file", ms[i].Path, "err", err)
				return
			}
		}
		if err := a.pairUp(storage); err != nil {
			slog.Error("search for doubles", "err", err)
			return
		}
		if len(ms) == 0 {
			break
		}
	}
	if mode != DoublesOnce || a.ctx.Err() != nil {
		return
	}
	var waiting int64 // for the volume to be measured: it tells where the sound begins
	if a.DB.Model(&model.Media{}).Where(huntable, storage).Where("NOT analyzed").Count(&waiting); waiting == 0 {
		a.DB.Model(&model.StorageLocation{}).Where("id = ? AND doubles = ?", storage, DoublesOnce).Update("doubles", "")
	}
}

// listenTo writes down what a track sounds like. One that cannot be read is not tried again until it changes.
func (a *App) listenTo(m *model.Media) error {
	a.measuring.Lock() // one at a time in the whole server, together with the tempo
	defer a.measuring.Unlock()
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return err
	}
	start := time.Now()
	p, err := d.Local(m.Path)
	if err != nil {
		if _, e := d.Stat(m.Path); errors.Is(e, fs.ErrNotExist) { // the next scan of the library finds out
			return nil
		}
		return err
	}
	if !a.wantsXray(m) || !a.calm() {
		raw, e := audio.Print(a.aside(a.ctx), p)
		if a.ctx.Err() != nil {
			return a.ctx.Err()
		}
		var f *audio.Format
		top := 0.0
		if e == nil {
			f, _ = audio.ProbeFormat(p)
			top, _ = audio.Top(a.aside(a.ctx), p, m.Length)
		}
		err = a.keepSound(m, raw, f, top, e)
	} else if _, err = a.examine(a.ctx, m, p, false); a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	if !d.IsLocal() {
		time.Sleep(time.Since(start) / 2)
	}
	return err
}

func soundOf(m *model.Media, print []uint32) twin.Sound {
	in, out := cues(&model.Media{Length: m.Length, AutoCueIn: m.AutoCueIn, AutoCueOut: m.AutoCueOut}, model.BroadcastConfig{AutoCue: true})
	return twin.Sound{Print: print, From: in, To: out, Long: m.Length}
}

// keepSound writes down what a track sounds like.
func (a *App) keepSound(m *model.Media, raw []byte, f *audio.Format, top float64, wrong error) error {
	s := model.MediaSound{MediaID: m.ID, Compared: true}
	if wrong != nil {
		slog.Info("no fingerprint", "file", m.Path, "why", wrong)
	} else {
		if f != nil {
			s.Codec, s.Kbps, s.Rate, s.Channels, s.Bits, s.Lossless = f.Codec, f.Kbps, f.Rate, f.Channels, f.Bits, f.Lossless
		}
		s.Top = top
		if k := soundOf(m, twin.Unpack(raw)).Marks(); k != nil && m.Length < audio.Listened {
			s.Marks, s.Compared = twin.Pack(k), false
			if err := os.WriteFile(a.printPath(m), raw, 0o644); err != nil {
				return err
			}
		}
	}
	return a.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&s).Error
}

// readSound takes the fingerprint of a track from the disk.
func (a *App) readSound(m *model.Media) (twin.Sound, error) {
	b, err := os.ReadFile(a.printPath(m))
	if errors.Is(err, fs.ErrNotExist) { // the data came from a backup, which leaves it out: it is made again
		a.DB.Delete(&model.MediaSound{}, m.ID)
	}
	return soundOf(m, twin.Unpack(b)), err
}

// forgetSound is for a file that is no longer the one that was listened to. What people said about it stays.
func (a *App) forgetSound(m *model.Media) {
	os.Remove(a.printPath(m))
	a.DB.Delete(&model.MediaXray{}, m.ID)
	a.DB.Delete(&model.MediaEnergy{}, m.ID)
	a.DB.Delete(&model.MediaSinging{}, m.ID)
	if a.DB.Delete(&model.MediaSound{}, m.ID).RowsAffected > 0 {
		a.DB.Where("(a_id = ? OR b_id = ?) AND NOT apart", m.ID, m.ID).Delete(&model.MediaPair{})
	}
}

// pairUp compares the tracks that were just listened to with all the others.
func (a *App) pairUp(storage uint) error {
	var rows []struct {
		model.Media
		Marks    []byte
		Compared bool
	}
	var fresh int64
	a.DB.Raw("SELECT count(*) FROM media_sounds s JOIN media m ON m.id = s.media_id WHERE m.storage_id = ? AND NOT s.compared", storage).Scan(&fresh)
	if fresh == 0 {
		return nil
	}
	if err := a.DB.Raw(`SELECT m.id, m.unique_id, m.length, m.auto_cue_in, m.auto_cue_out, s.marks, s.compared FROM media_sounds s JOIN media m ON m.id = s.media_id
		WHERE m.storage_id = ? AND s.marks IS NOT NULL ORDER BY m.id`, storage).Scan(&rows).Error; err != nil {
		return err
	}
	list := make([][]uint32, len(rows))
	for i := range rows {
		list[i] = twin.Unpack(rows[i].Marks)
	}
	var found []model.MediaPair
	var left twin.Sound
	at, done := -1, []uint{}
	twin.Pairs(list, func(i int) bool { return !rows[i].Compared }, func(i, j int) {
		if a.ctx.Err() != nil {
			return
		}
		var err error
		if at != i {
			if left, err = a.readSound(&rows[i].Media); err != nil {
				return
			}
			at = i
		}
		right, err := a.readSound(&rows[j].Media)
		if err != nil {
			return
		}
		m, x, y := twin.Match{}, i, j
		if rows[i].ID < rows[j].ID {
			m = twin.Compare(left, right)
		} else {
			m, x, y = twin.Compare(right, left), j, i
		}
		if m.Same || m.Alike {
			found = append(found, model.MediaPair{AID: rows[x].ID, BID: rows[y].ID, Same: m.Same, Lacks: m.Lacks, More: m.More, Odd: m.Odd})
		}
	})
	if a.ctx.Err() != nil {
		return nil
	}
	if len(found) > 0 {
		if err := a.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "a_id"}, {Name: "b_id"}}, DoUpdates: clause.AssignmentColumns([]string{"same", "lacks", "more", "odd"})}).CreateInBatches(found, 500).Error; err != nil {
			return err
		}
	}
	for i := range rows {
		if !rows[i].Compared {
			done = append(done, rows[i].ID)
		}
	}
	for part := range slices.Chunk(done, 1000) {
		a.DB.Model(&model.MediaSound{}).Where("media_id IN ?", part).Update("compared", true)
	}
	if len(found) > 0 {
		for _, s := range a.storageStations(storage) {
			a.Bus.Publish(s, "media", nil, false)
		}
	}
	return nil
}

// Copy is one of the files of the same recording.
type Copy struct {
	model.Media
	Codec    string   `json:"codec"`
	Kbps     int      `json:"kbps"`
	Rate     int      `json:"rate"`
	Channels int      `json:"channels"`
	Bits     int      `json:"bits"`
	Lossless bool     `json:"lossless"`
	Top      float64  `json:"top"`
	Was      int      `gorm:"-" json:"was"`   // kbit/s it was once saved at, when it pretends to be better than that
	Lacks    float64  `gorm:"-" json:"lacks"` // seconds of music that another copy has
	Odd      float64  `gorm:"-" json:"odd"`   // where it begins to differ from the first one of the group
	Names    uint     `gorm:"-" json:"names"` // if this one is kept: whose title and artist are used
	Words    []string `gorm:"-" json:"words"` // live, remix…: what the name says about the version
	Plays    int64    `gorm:"-" json:"plays"`
	sound    float64  // how good it is
}

// Group is the files of a recording, the best one first.
type Group struct {
	Copies []Copy `json:"copies"`
	Doubt  bool   `json:"doubt"` // the names talk about different versions
	Spare  int64  `json:"spare"` // bytes that the others take
}

// what a name says when two recordings that sound alike are not the same thing. Each in the languages of whoever names files.
var versions = regexp.MustCompile(`(?i)\b(live|dal vivo|remix|rmx|edit|extended|acoustic|acustic[ao]|unplugged|instrumental|strumentale|karaoke|clean|explicit|remaster(?:ed|izzato)?|demo|cover|bootleg|mashup|dub|reprise)\b`)

func wordsOf(m *model.Media) []string {
	set := map[string]bool{}
	for _, w := range versions.FindAllString(m.Title+" "+strings.NewReplacer("_", " ", "-", " ").Replace(path.Base(m.Path)), -1) {
		set[strings.ToLower(w)] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// judge gives each copy its mark and puts the best one first: the whole song, then the sound, then what is written about it.
func judge(l []Copy) {
	top := 0.0
	for _, c := range l {
		top = max(top, c.Top)
	}
	for i := range l {
		c := &l[i]
		worth := map[string]float64{"aac": 1.3, "vorbis": 1.3, "opus": 1.6}[c.Codec]
		c.sound = float64(c.Kbps) * cmp.Or(worth, 1) * 2 / float64(min(max(c.Channels, 1), 2))
		if c.Lossless {
			c.sound = 1000 + float64(min(c.Bits, 24)) + float64(min(c.Rate, 96000))/4000
		}
		if c.Top > 0 && top-c.Top >= 1 { // another copy has the high notes that this one lost
			for _, x := range []struct {
				khz  float64
				kbps int
			}{{16.3, 96}, {17.9, 128}, {19.8, 192}} {
				if c.Top < x.khz && c.sound > float64(x.kbps)*1.35 {
					c.sound, c.Was = float64(x.kbps), x.kbps
				}
			}
		}
	}
	details := func(c *Copy) (n int) {
		for _, s := range []string{c.Artist, c.Album, c.Genre, c.Year, c.Label, c.Composer, c.ISRC} {
			n += min(len(s), 1)
		}
		return n + int(min(c.ArtAt, 1))
	}
	slices.SortStableFunc(l, func(x, y Copy) int {
		if d := x.Lacks - y.Lacks; d > 2 || d < -2 {
			return cmp.Compare(x.Lacks, y.Lacks)
		}
		return cmp.Or(cmp.Compare(y.sound, x.sound), cmp.Compare(y.Channels, x.Channels), cmp.Compare(details(&y), details(&x)), cmp.Compare(y.Plays, x.Plays), cmp.Compare(x.ID, y.ID))
	})
	for i := range l {
		l[i].Names = l[i].ID
		if !credited(&l[i].Media) {
			for _, c := range l {
				if credited(&c.Media) {
					l[i].Names = c.ID
					break
				}
			}
		}
	}
}

// credited tells whether somebody wrote who sings what: a title alone is usually the name of the file.
func credited(m *model.Media) bool { return m.Artist != "" && m.Title != "" }

// DoubleGroups puts together the files of each recording. kind is same, or similar: two by two, versions of a song; or apart, those
// that somebody said are not the same.
func (a *App) DoubleGroups(storage uint, kind string, offset, limit int) (groups []Group, total int, spare int64, err error) {
	groups = []Group{}
	where := map[string]string{"similar": "NOT p.same AND NOT p.apart", "apart": "p.apart"}[kind]
	var ps []model.MediaPair
	if err = a.DB.Raw("SELECT p.* FROM media_pairs p JOIN media m ON m.id = p.a_id WHERE m.storage_id = ? AND "+cmp.Or(where, "p.same AND NOT p.apart")+" ORDER BY p.a_id, p.b_id", storage).Scan(&ps).Error; err != nil {
		return
	}
	var apart []model.MediaPair
	var sets [][]uint
	if where != "" {
		for _, p := range ps {
			sets = append(sets, []uint{p.AID, p.BID})
		}
	} else {
		if err = a.DB.Raw("SELECT p.* FROM media_pairs p JOIN media m ON m.id = p.a_id WHERE m.storage_id = ? AND p.apart", storage).Scan(&apart).Error; err != nil {
			return
		}
		sets = connected(ps, apart)
	}
	total = len(sets)
	if where != "" { // only what the page shows
		sets = sets[min(offset, total):min(offset+limit, total)]
	}
	known := map[uint]Copy{}
	for part := range slices.Chunk(slices.Concat(sets...), 1000) {
		var rows []Copy
		if err = a.DB.Table("media AS m").Select("m.*, s.codec, s.kbps, s.rate, s.channels, s.bits, s.lossless, s.top").Joins("LEFT JOIN media_sounds s ON s.media_id = m.id").Where("m.id IN ?", part).Scan(&rows).Error; err != nil {
			return
		}
		for _, c := range rows {
			known[c.ID] = c
		}
	}
	lacks := map[uint]float64{}
	odd := map[uint]float64{}
	for _, p := range ps {
		lacks[p.AID], lacks[p.BID] = max(lacks[p.AID], p.Lacks), max(lacks[p.BID], p.More)
		odd[p.BID] = p.Odd
	}
	for _, ids := range sets {
		g := Group{}
		for _, id := range ids {
			if c, ok := known[id]; ok {
				c.Lacks, c.Words = lacks[id], wordsOf(&c.Media)
				c.Lyrics = ""
				g.Copies = append(g.Copies, c)
			}
		}
		if len(g.Copies) < 2 {
			continue
		}
		judge(g.Copies)
		for i := range g.Copies {
			if i > 0 {
				g.Spare += g.Copies[i].Size
				g.Doubt = g.Doubt || !slices.Equal(g.Copies[i].Words, g.Copies[0].Words)
			}
			if where != "" {
				g.Copies[i].Odd = odd[ids[1]]
			}
		}
		spare += g.Spare
		groups = append(groups, g)
	}
	if where == "" {
		total = len(groups)
		slices.SortStableFunc(groups, func(x, y Group) int { return cmp.Compare(y.Spare, x.Spare) }) // where there is more to gain
		groups = groups[min(offset, total):min(offset+limit, total)]
	}
	return
}

// connected makes groups out of pairs: if a is b and b is c, they are three copies. Two that somebody set apart never end up
// together, even when a third one is like both.
func connected(same, apart []model.MediaPair) (out [][]uint) {
	of, in, no := map[uint]uint{}, map[uint][]uint{}, map[[2]uint]bool{}
	for _, p := range apart {
		no[[2]uint{p.AID, p.BID}], no[[2]uint{p.BID, p.AID}] = true, true
	}
	for _, p := range same {
		for _, x := range []uint{p.AID, p.BID} {
			if of[x] == 0 {
				of[x], in[x] = x, []uint{x}
			}
		}
		x, y := of[p.AID], of[p.BID]
		if x == y || slices.ContainsFunc(in[x], func(i uint) bool { return slices.ContainsFunc(in[y], func(j uint) bool { return no[[2]uint{i, j}] }) }) {
			continue
		}
		for _, j := range in[y] {
			of[j] = x
		}
		in[x] = append(in[x], in[y]...)
		delete(in, y)
	}
	for _, r := range slices.Sorted(maps.Keys(in)) {
		if len(in[r]) > 1 {
			out = append(out, in[r])
		}
	}
	return out
}

// SetApart remembers that some tracks are not the same recording as another, or that they are after all.
func (a *App) SetApart(storage uint, one uint, others []uint, apart bool) error {
	var n int64
	if a.DB.Model(&model.Media{}).Where("storage_id = ? AND id IN ?", storage, append(others, one)).Count(&n); int(n) != len(others)+1 {
		return errListChanged
	}
	for _, x := range others {
		p := model.MediaPair{AID: min(one, x), BID: max(one, x), Same: true, Apart: apart} // new only when a third one put them together
		if err := a.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "a_id"}, {Name: "b_id"}}, DoUpdates: clause.AssignmentColumns([]string{"apart"})}).Create(&p).Error; err != nil {
			return err
		}
	}
	return nil
}
