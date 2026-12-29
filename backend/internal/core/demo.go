package core

import (
	"os"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// CreateDemo prepares a demo station with music generated on the spot.
func (a *App) CreateDemo(timezone string) (*model.Station, error) {
	st := &model.Station{Name: a.T(i18n.Key("demo_radio")), ShortName: "demo", Timezone: timezone, Description: a.T(i18n.Key("demo_station_the_music_is_generated")), Genre: a.T(i18n.Key("variety")),
		IsEnabled: true, EnablePublicPage: true, EnableRequests: true, RequestThreshold: 10, EnableStreamers: true, EnableHLS: true, EnableVotes: true, EnableMessages: true, HistoryItems: 5,
		Branding: model.Branding{Accent: "#e4572e", Tagline: a.T(i18n.Key("testing_one_two"))}}
	if err := a.CreateStation(st); err != nil {
		return nil, err
	}
	var pl model.Playlist
	a.DB.Where("station_id = ?", st.ID).First(&pl)
	jingles := model.Playlist{StationID: st.ID, Name: a.T(i18n.Key("jingles")), Description: a.T(i18n.Key("one_jingle_every_3_tracks")), Color: "#c7932a", IsEnabled: true, Type: model.PlaylistPerSongs, PerSongs: 3, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, IsJingle: true, CreatedAt: time.Now()}
	a.DB.Create(&jingles)
	add := func(render func(string) error, tags map[string]string, name string, playlist uint) error {
		wav, mp3, out := a.Path("tmp", Token(8)+".wav"), a.Path("tmp", Token(8)+".mp3"), a.Path("tmp", Token(8)+".mp3")
		defer func() { os.Remove(wav); os.Remove(mp3); os.Remove(out) }()
		if err := render(wav); err != nil {
			return err
		}
		if err := audio.Convert(wav, mp3, "mp3", 192); err != nil {
			return err
		}
		if err := audio.WriteTags(mp3, out, tags, ""); err != nil {
			return err
		}
		m, err := a.StoreUpload(st.MediaStorageID, name, out)
		if err != nil {
			return err
		}
		a.AddToPlaylist(playlist, []uint{m.ID}, false)
		return nil
	}
	for _, t := range audio.DemoTracks() {
		if err := add(func(p string) error { return audio.RenderDemo(t, p) }, map[string]string{"title": t.Title, "artist": t.Artist, "album": t.Album, "genre": t.Genre}, "Demo/"+SafeName(t.Artist+" - "+t.Title+".mp3"), pl.ID); err != nil {
			return st, err
		}
	}
	if err := add(audio.RenderJingle, map[string]string{"title": a.T(i18n.Key("jingle")), "artist": st.Name}, "Demo/Jingle.mp3", jingles.ID); err != nil {
		return st, err
	}
	a.DropJingles(st.ID)
	return st, a.Engine(st.ID).Start()
}
