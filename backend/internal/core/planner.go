package core

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"

	"openregia/internal/model"
	"openregia/internal/schedule"
)

// plItem è un brano candidato di una playlist.
type plItem struct {
	RowID   uint
	MediaID uint
	SongID  string
	Title   string
	Artist  string
}

type itemSource interface {
	// Pending restituisce i brani ancora da suonare in questo giro, già ordinati.
	Pending(pl *model.Playlist, limit int) []plItem
	// Reset ricomincia il giro della playlist.
	Reset(pl *model.Playlist, at time.Time)
}

// played è un passaggio già avvenuto oppure già in coda, dal più recente.
type played struct {
	PlaylistID uint
	SongID     string
	Artist     string
	At         time.Time
	Jingle     bool
}

type pick struct {
	Playlist *model.Playlist
	Item     plItem
	Log      []string
}

// planner sceglie cosa mandare in onda a un certo istante. Non tocca il database:
// lo stato "ultima volta suonata" si ricava sempre da storico più coda, così
// cancellare la coda non lascia contatori sbagliati.
type planner struct {
	pls     []*model.Playlist
	items   itemSource
	recent  []played
	dup     time.Duration
	rnd     *rand.Rand
	loc     *time.Location
	starved map[uint]bool // playlist senza brani disponibili in questo giro
}

func (p *planner) lastPlayed(id uint) (time.Time, int, bool) {
	songs := 0
	for _, h := range p.recent {
		if h.PlaylistID == id {
			return h.At, songs, true
		}
		if !h.Jingle {
			songs++
		}
	}
	return time.Time{}, songs, false
}

// scheduled dice se la playlist ha un orario e se adesso è il suo momento.
func (p *planner) scheduled(pl *model.Playlist, at time.Time) (has, active bool, occ schedule.Occurrence, item model.ScheduleItem) {
	if len(pl.Schedule) == 0 {
		return false, true, schedule.Occurrence{}, model.ScheduleItem{}
	}
	it, o, ok := schedule.Current(pl.Schedule, at.In(p.loc))
	if !ok { // una partenza "a orario singolo" già cominciata continua fino a esaurire i brani
		local := at.In(p.loc)
		for _, s := range schedule.Between(pl.Schedule, local.Add(-12*time.Hour), local) {
			if s.Point && !pl.QueueResetAt.Before(s.Start) && !local.Before(s.Start) {
				return true, true, s.Occurrence, s.Item
			}
		}
	}
	return true, ok, o, it
}

func (p *planner) due(pl *model.Playlist, at time.Time) (bool, string) {
	last, songs, ever := p.lastPlayed(pl.ID)
	switch pl.Type {
	case model.PlaylistPerSongs:
		n := max(pl.PerSongs, 1)
		return songs >= n, fmt.Sprintf("sono passati %d brani su %d", songs, n)
	case model.PlaylistPerMinutes:
		m := time.Duration(max(pl.PerMinutes, 1)) * time.Minute
		return !ever || at.Sub(last) >= m, fmt.Sprintf("ogni %d minuti", pl.PerMinutes)
	case model.PlaylistPerHour:
		l := at.In(p.loc)
		target := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), pl.PerHourMinute, 0, 0, p.loc)
		if target.After(l) {
			target = target.Add(-time.Hour)
		}
		return l.Sub(target) < schedule.PointWindow && (!ever || last.Before(target)), fmt.Sprintf("al minuto %02d di ogni ora", pl.PerHourMinute)
	}
	return false, ""
}

// next restituisce il prossimo brano, o l'intero blocco se tocca a una scaletta.
func (p *planner) next(at time.Time) []pick {
	if p.starved == nil {
		p.starved = map[uint]bool{}
	}
	inGroup := map[uint]bool{}
	for _, pl := range p.pls {
		if pl.IsEnabled && pl.Source == model.SourceGroup {
			for _, m := range pl.Members {
				inGroup[m.PlaylistID] = true
			}
		}
	}
	type cand struct {
		pl  *model.Playlist
		why string
	}
	var special, specialSched, sched, general []cand
	for _, pl := range p.pls {
		if !pl.IsEnabled || pl.Type == model.PlaylistAdvanced || (pl.Source == model.SourceRemote && pl.RemoteType != "playlist") {
			continue
		}
		has, active, _, _ := p.scheduled(pl, at)
		if !active {
			continue
		}
		if pl.Type != model.PlaylistDefault {
			if ok, why := p.due(pl, at); ok {
				if has {
					specialSched = append(specialSched, cand{pl, "in palinsesto, " + why})
				} else {
					special = append(special, cand{pl, why})
				}
			}
			continue
		}
		if has {
			sched = append(sched, cand{pl, "in palinsesto a quest'ora"})
		} else if !inGroup[pl.ID] { // chi fa parte di una scaletta suona solo da lì
			general = append(general, cand{pl, "rotazione generale"})
		}
	}
	for _, tier := range [][]cand{specialSched, special, sched, general} {
		for len(tier) > 0 {
			total := 0
			for _, c := range tier {
				total += max(c.pl.Weight, 1)
			}
			r, i := p.rnd.Intn(total), 0
			for ; i < len(tier)-1; i++ {
				if r -= max(tier[i].pl.Weight, 1); r < 0 {
					break
				}
			}
			c := tier[i]
			if out := p.fromPlaylist(c.pl, at, 0); len(out) > 0 {
				for j := range out {
					out[j].Log = append([]string{fmt.Sprintf("Playlist «%s»: %s", c.pl.Name, c.why)}, out[j].Log...)
				}
				return out
			}
			tier = append(tier[:i:i], tier[i+1:]...)
		}
	}
	return nil
}

func (p *planner) fromPlaylist(pl *model.Playlist, at time.Time, depth int) []pick {
	if pl.Source == model.SourceGroup {
		if depth > 0 {
			return nil // niente scalette dentro le scalette
		}
		byID := map[uint]*model.Playlist{}
		for _, x := range p.pls {
			byID[x.ID] = x
		}
		var out []pick
		for _, m := range pl.Members {
			sub := byID[m.PlaylistID]
			if sub == nil || !sub.IsEnabled {
				continue
			}
			for range max(m.Count, 1) {
				got := p.fromPlaylist(sub, at, depth+1)
				if len(got) == 0 {
					break
				}
				got[0].Log = append(got[0].Log, fmt.Sprintf("slot della scaletta «%s»", pl.Name))
				out = append(out, got...)
				p.remember(sub, got[0].Item, at)
				// la scaletta stessa conta come suonata, per le regole "ogni N"
			}
		}
		if len(out) > 0 {
			p.recent = append([]played{{PlaylistID: pl.ID, At: at, Jingle: true}}, p.recent...)
		}
		return out
	}
	if pl.Source == model.SourceRemote {
		return []pick{{Playlist: pl, Log: []string{"elenco remoto"}}}
	}
	return p.pickSong(pl, at)
}

func (p *planner) remember(pl *model.Playlist, it plItem, at time.Time) {
	p.recent = append([]played{{pl.ID, it.SongID, it.Artist, at, pl.IsJingle}}, p.recent...)
}

func (p *planner) pickSong(pl *model.Playlist, at time.Time) []pick {
	if p.starved[pl.ID] {
		return nil
	}
	has, active, occ, item := p.scheduled(pl, at)
	once := has && active && (item.LoopOnce || occ.Point)
	if once && pl.QueueResetAt.Before(occ.Start) { // nuova fascia: si riparte dall'inizio
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
	}
	list := p.items.Pending(pl, 200)
	if len(list) == 0 && !once {
		p.items.Reset(pl, at)
		pl.QueueResetAt = at
		list = p.items.Pending(pl, 200)
	}
	if len(list) == 0 {
		if p.starved == nil {
			p.starved = map[uint]bool{}
		}
		p.starved[pl.ID] = true
		return nil
	}
	it, why := p.choose(pl, list, at)
	return []pick{{Playlist: pl, Item: it, Log: []string{why}}}
}

// choose evita di ripetere brano e artista entro la finestra configurata. Quando
// non è possibile allenta le regole, invece di restare senza musica.
func (p *planner) choose(pl *model.Playlist, list []plItem, at time.Time) (plItem, string) {
	if pl.Order == model.OrderSequential {
		return list[0], "ordine sequenziale"
	}
	if pl.IsJingle || len(list) == 1 {
		return list[0], "primo disponibile"
	}
	songAt, artistAt := map[string]time.Time{}, map[string]time.Time{}
	var lastSong string
	for i, h := range p.recent {
		if i == 0 {
			lastSong = h.SongID
		}
		if _, ok := songAt[h.SongID]; !ok && h.SongID != "" {
			songAt[h.SongID] = h.At
		}
		a := artistKey(h.Artist)
		if _, ok := artistAt[a]; !ok && a != "" {
			artistAt[a] = h.At
		}
	}
	if !pl.AvoidDuplicates || p.dup <= 0 {
		for _, it := range list {
			if it.SongID != lastSong {
				return it, "controllo ripetizioni spento"
			}
		}
		return list[0], "unico brano rimasto"
	}
	fresh := func(m map[string]time.Time, k string) bool {
		t, ok := m[k]
		return k == "" || !ok || at.Sub(t) >= p.dup
	}
	for _, it := range list {
		if fresh(songAt, it.SongID) && fresh(artistAt, artistKey(it.Artist)) {
			return it, "brano e artista non ancora sentiti di recente"
		}
	}
	for _, it := range list {
		if fresh(songAt, it.SongID) {
			return it, "artista già sentito di recente, brano nuovo"
		}
	}
	best := append([]plItem(nil), list...)
	sort.SliceStable(best, func(i, j int) bool { return songAt[best[i].SongID].Before(songAt[best[j].SongID]) })
	return best[0], "tutti i brani sono recenti: scelto quello sentito meno di recente"
}

func artistKey(a string) string { return strings.ToLower(strings.TrimSpace(a)) }
