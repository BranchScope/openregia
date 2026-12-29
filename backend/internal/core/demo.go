package core

import (
	"os"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// CreateDemo prepara una stazione di prova con musica generata sul momento.
func (a *App) CreateDemo() (*model.Station, error) {
	st := &model.Station{Name: "Radio Prova", ShortName: "radio-prova", Description: "Stazione dimostrativa: la musica è generata da OpenRegia ed è libera da diritti.", Genre: "Varia", Timezone: "Europe/Rome",
		IsEnabled: true, EnablePublicPage: true, EnableRequests: true, RequestThreshold: 10, EnableStreamers: true, EnableOnDemand: true, EnableHLS: true, EnableVotes: true, EnableMessages: true, HistoryItems: 5,
		Broadcast: model.DefaultBroadcast(), Branding: model.Branding{Accent: "#e4572e", Tagline: "Prove tecniche di trasmissione"}}
	if err := a.CreateStation(st); err != nil {
		return nil, err
	}
	var pl model.Playlist
	a.DB.Where("station_id = ?", st.ID).First(&pl)
	jingles := model.Playlist{StationID: st.ID, Name: "Sigle", Description: "Una sigla ogni 3 brani", Color: "#c7932a", IsEnabled: true, Type: model.PlaylistPerSongs, PerSongs: 3, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, IsJingle: true, CreatedAt: time.Now()}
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
		if err := add(func(p string) error { return audio.RenderDemo(t, p) }, map[string]string{"title": t.Title, "artist": t.Artist, "album": t.Album, "genre": t.Genre}, "Dimostrazione/"+SafeName(t.Artist+" - "+t.Title+".mp3"), pl.ID); err != nil {
			return st, err
		}
	}
	if err := add(audio.RenderJingle, map[string]string{"title": "Sigla", "artist": st.Name}, "Sigle/Sigla.mp3", jingles.ID); err != nil {
		return st, err
	}
	a.DropJingles(st.ID)
	return st, a.Engine(st.ID).Start()
}
