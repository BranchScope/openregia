package core

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestMusicIn(t *testing.T) {
	said := func(l []model.Stretch) (out string) {
		for _, s := range l {
			out += fmt.Sprintf("%s %g-%g %s;", s.Kind, s.From, s.To, s.Name)
		}
		return out
	}
	parts := []audioBit{{From: 0, To: 2, Kind: "quiet"}, {From: 2, To: 30, Kind: "music"}, {From: 30, To: 38, Kind: "both"}, {From: 38, To: 200, Kind: "talk"}, {From: 200, To: 380, Kind: "music"}, {From: 380, To: 383, Kind: "talk"}, {From: 383, To: 500, Kind: "music"}, {From: 500, To: 900, Kind: "talk"}}
	for _, x := range []struct {
		songs []model.Stretch
		want  string
	}{
		{nil, "music 0-38 ;music 200-500 ;"}, // three seconds between two songs say nothing
		{[]model.Stretch{{From: 198, To: 384, Kind: "song", Name: "A - B"}, {From: 700, To: 897, Kind: "song", Name: "C - D"}}, "music 0-38 ;song 198-500 A - B;song 700-900 C - D;"},
	} {
		if s := said(musicIn(parts, x.songs, 900)); s != x.want {
			t.Errorf("%q, want %q", s, x.want)
		}
	}
	l := musicIn(parts, nil, 900)
	l[1].Keep = true
	l = append(l, model.Stretch{From: 850, To: 2000, Kind: "hand"})
	if cuts, n := leftOut(l, 900); len(cuts) != 2 || n != 88 {
		t.Error(cuts, n)
	}
	x := model.ArchiveItem{Public: true, State: "ready", Path: "x", Of: "t1", Stretches: l}
	x.Made = madeOf(&x)
	if !Showing(&x) {
		t.Error("it is not shown")
	}
	if x.Stretches[1].Keep = false; Showing(&x) {
		t.Error("the music was taken out of the page, not of the sound")
	}
}

// Who changes their mind after a piece is in the open archive is listened to from that moment: the recording goes, and so does the name.
func TestDBArchiveListensToWhoChangesTheirMind(t *testing.T) {
	a, e := trial(t)
	now := time.Now()
	st := e.Station()
	st.Consent = model.Consent{On: true, Uses: []string{"podcast"}, Since: &now}
	st.Archive.On = true
	e.st.Store(&st)
	piece := func(session uint) (*model.MemoryEntry, *model.ArchiveItem) {
		m := &model.MemoryEntry{StationID: e.id, SessionID: session, PieceID: session + 100, At: now, Title: "An evening"}
		if err := a.DB.Create(m).Error; err != nil {
			t.Fatal(err)
		}
		x := &model.ArchiveItem{StationID: e.id, EntryID: m.ID, Title: "An evening", Day: "1998", People: []string{"Ada", "Bruno"}, Pictures: []model.ArchivePicture{}, Stretches: []model.Stretch{}, Public: true, State: "ready", Path: "x.mp3", Of: "1", Made: "1"}
		if err := a.DB.Create(x).Error; err != nil {
			t.Fatal(err)
		}
		return m, x
	}
	live, x := piece(1)
	tape, y := piece(2)
	g := &model.GuestConsent{StationID: e.id, Name: "Ada", AnsweredAt: &now, Asked: []string{"podcast"}, Agreed: []string{"podcast"}, Sessions: []uint{1}, CreatedAt: now}
	ada := &model.MemoryPerson{StationID: e.id, Name: "Ada", Others: []string{}, Public: true, PersonYes: &now, CreatedAt: now}
	for _, v := range []any{g, ada} {
		if err := a.DB.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []*model.MemoryEntry{live, tape} {
		if err := a.DB.Create(&model.MemoryVisit{StationID: e.id, EntryID: m.ID, PersonID: ada.ID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	see := func(why string, recordings int, names ...string) {
		t.Helper()
		l, err := a.Opened(e.id)
		if err != nil || len(l) != recordings {
			t.Errorf("%s: everybody hears %d pieces, not %d (%v)", why, len(l), recordings, err)
		}
		if _, err := a.OpenedOne(e.id, x.ID); (err == nil) != (recordings == 2) {
			t.Errorf("%s: by its address the recording answers %v", why, err)
		}
		for i := range l {
			if !slices.Equal(l[i].People, names) {
				t.Errorf("%s: the names are %v, not %v", why, l[i].People, names)
			}
		}
		if z, err := a.OpenedOne(e.id, y.ID); err != nil || !slices.Equal(z.People, names) {
			t.Errorf("%s: by its address the names are not %v (%v)", why, names, err)
		}
	}
	see("everybody said yes", 2, "Ada", "Bruno")
	if err := a.PersonAnswers(ada, false); err != nil {
		t.Fatal(err)
	}
	see("no page for Ada", 2, "Bruno")
	g.Withdrawn = map[string]time.Time{"podcast": now}
	if err := a.DB.Model(g).Select("Withdrawn").Updates(g).Error; err != nil {
		t.Fatal(err)
	}
	see("Ada takes her yes back", 1, "Bruno")
}
