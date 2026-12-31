package find

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const answer = `{"contents":{"tabs":[{"x":{"contents":[
{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"aaaaaaaaaaa"},
 "thumbnail":{"musicThumbnailRenderer":{"thumbnail":{"thumbnails":[{"url":"https://pic/a=w60-h60-l90-rj"},{"url":"https://pic/a=w120-h120-l90-rj"}]}}},
 "badges":[{"musicInlineBadgeRenderer":{"icon":{"iconType":"MUSIC_EXPLICIT_BADGE"}}}],
 "flexColumns":[
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Blue Harbor"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[
  {"text":"Lina Rossi","navigationEndpoint":{"browseEndpoint":{"browseEndpointContextSupportedConfigs":{"browseEndpointContextMusicConfig":{"pageType":"MUSIC_PAGE_TYPE_ARTIST"}}}}},
  {"text":" & "},
  {"text":"The Quays","navigationEndpoint":{"browseEndpoint":{"browseEndpointContextSupportedConfigs":{"browseEndpointContextMusicConfig":{"pageType":"MUSIC_PAGE_TYPE_ARTIST"}}}}},
  {"text":" • "},
  {"text":"Night Boats","navigationEndpoint":{"browseEndpoint":{"browseEndpointContextSupportedConfigs":{"browseEndpointContextMusicConfig":{"pageType":"MUSIC_PAGE_TYPE_ALBUM"}}}}},
  {"text":" • "},{"text":"3:41"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"12M plays"}]}}}]}},
{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"bbbbbbbbbbb"},"flexColumns":[
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Blue Harbor (Live)"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Somebody"},{"text":" • "},{"text":"1:02:03"}]}}}]}},
{"musicResponsiveListItemRenderer":{"flexColumns":[]}}]}}]}}`

func TestYouTubeSongs(t *testing.T) {
	l, _, err := youtubeSongs([]byte(answer))
	if err != nil || len(l) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	a, b := l[0], l[1]
	if a.ID != "aaaaaaaaaaa" || a.Title != "Blue Harbor" || !slices.Equal(a.Artists, []string{"Lina Rossi", "The Quays"}) || a.Album != "Night Boats" || a.Seconds != 221 || !a.Explicit || a.Cover != "https://pic/a=w1000-h1000-l90-rj" {
		t.Errorf("%+v", a)
	}
	if !slices.Equal(b.Artists, []string{"Somebody"}) || b.Seconds != 3723 {
		t.Errorf("%+v", b)
	}
	more, next, err := youtubeSongs([]byte(`{"continuationContents":{"musicShelfContinuation":{"contents":[],"continuations":[{"nextContinuationData":{"continuation":"Ab-_%3D"}}]}}}`))
	if err != nil || len(more) != 0 || next != "Ab-_%3D" {
		t.Error("the word for the next songs", more, next, err)
	}
	if l, next, err := YouTube(t.Context(), "x", "a b&key=1"); len(l) != 0 || next != "" || err != nil {
		t.Error("a word that is not one of theirs is not sent", l, next, err)
	}
	if _, _, err := youtubeSongs([]byte(`{"error":{}}`)); err == nil {
		t.Error("an answer of another shape is not an empty list")
	}
}

func TestSpotify(t *testing.T) {
	for s, want := range map[string]string{
		"https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M?si=1":     "playlist 37i9dQZF1DXcBWIGoYBM5M",
		"https://open.spotify.com/intl-it/track/3h5T5JypYU7huFiVYhv1dr":     "track 3h5T5JypYU7huFiVYhv1dr",
		"spotify:album:3h5T5JypYU7huFiVYhv1dr":                              "album 3h5T5JypYU7huFiVYhv1dr",
		"https://open.spotify.com/user/somebody":                            "",
		"https://open.spotify.com.example.org/track/3h5T5JypYU7huFiVYhv1dr": "",
		"https://open.spotify.com/track/../../x":                            "",
		"http://127.0.0.1/track/3h5T5JypYU7huFiVYhv1dr":                     "",
	} {
		kind, id, ok := Link(s)
		if got := kind + " " + id; ok != (want != "") || ok && got != want {
			t.Errorf("%s: %q %v", s, got, ok)
		}
	}
	page := func(entity string) []byte {
		return []byte(`<html><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"state":{"data":{"entity":` + entity + `}}}}}</script></html>`)
	}
	l, err := spotifyList(page(`{"type":"playlist","name":"Evenings","coverArt":{"sources":[{"url":"https://pic/1"}]},"trackList":[{"uri":"spotify:track:1","title":"Blue Harbor","subtitle":"Lina Rossi,` + "\u00a0" + `The Quays","duration":221400,"entityType":"track"},{"uri":"spotify:episode:2","title":"A talk","entityType":"episode"}]}`))
	if err != nil || l.Name != "Evenings" || len(l.Songs) != 1 || !slices.Equal(l.Songs[0].Artists, []string{"Lina Rossi", "The Quays"}) || l.Songs[0].Seconds != 221.4 {
		t.Errorf("%+v %v", l, err)
	}
	l, err = spotifyList(page(`{"type":"track","name":"Blue Harbor","artists":[{"name":"Lina Rossi"}],"duration":221400}`))
	if err != nil || len(l.Songs) != 1 || l.Songs[0].Artists[0] != "Lina Rossi" {
		t.Errorf("%+v %v", l, err)
	}
	if _, err = spotifyList([]byte("<html>")); err == nil {
		t.Error("an empty page is not a list")
	}
}

func TestBest(t *testing.T) {
	want := Song{Title: "Così sia (feat. The Quays) - Remastered 2011", Artists: []string{"Lina Rossi"}, Seconds: 221}
	found := []Song{
		{Title: "Cosi sia (Live)", Artists: []string{"Lina Rossi"}, Seconds: 260},
		{Title: "Così sia", Artists: []string{"Karaoke Kings"}, Seconds: 221},
		{Title: "Così Sia", Artists: []string{"Lina Rossi", "The Quays"}, Seconds: 222},
		{Title: "Another song", Artists: []string{"Lina Rossi"}, Seconds: 221},
	}
	if i, sure := Best(want, found); i != 2 || sure < 0.95 {
		t.Errorf("%d %.2f", i, sure)
	}
	for _, i := range []int{0, 1, 3} {
		if x := Alike(want, found[i]); x >= Enough {
			t.Errorf("%s by %s: %.2f, too sure", found[i].Title, found[i].Artists, x)
		}
	}
	if i, _ := Best(want, nil); i != -1 {
		t.Error(i)
	}
}

// TestOutside asks for real. It needs the internet, so only on request: FIND=1 go test ./internal/find
func TestOutside(t *testing.T) {
	if os.Getenv("FIND") == "" {
		t.Skip()
	}
	l, err := Spotify(context.Background(), "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(l.Name, len(l.Songs))
	sure := 0
	for _, s := range l.Songs[:10] {
		found, _, err := YouTube(context.Background(), s.Title+" "+s.Artists[0], "")
		if err != nil {
			t.Fatal(err)
		}
		i, x := Best(s, found)
		t.Logf("%.2f %s, %v -> %+v", x, s.Title, s.Artists, found[max(i, 0)])
		if x >= Enough {
			sure++
		}
	}
	if sure < 8 {
		t.Errorf("only %d songs out of 10", sure)
	}
}

func TestGate(t *testing.T) {
	var g gate
	for i := range gateFree {
		if wait, err := g.line(); wait > 0 || err != nil {
			t.Fatal(i, wait, err)
		}
	}
	one, _ := g.line()
	two, _ := g.line()
	if one < gateEvery*9/10 || one > gateEvery || two < gateEvery*19/10 || two > 2*gateEvery {
		t.Error("the others go one at a time", one, two)
	}
	g.at = g.at.Add(-time.Hour)
	if wait, _ := g.line(); wait > 0 || g.free != gateFree-1 {
		t.Error("after a rest they are free again, but no more than before", wait, g.free)
	}
	g.close()
	if err := g.enter(context.Background()); !errors.Is(err, ErrSlow) {
		t.Error("shut", err)
	}
	var m memory
	m.put("a", []Song{{ID: "1"}}, "more")
	l, next, ok := m.get("a")
	l[0].ID = "2"
	if again, _, _ := m.get("a"); !ok || next != "more" || again[0].ID != "1" {
		t.Error("what is remembered must not change", again)
	}
	if _, _, ok := m.get("b"); ok {
		t.Error("never asked")
	}
}

// With FIND=1, the whole way: the program is downloaded and brings a song that anybody may copy (Creative Commons).
func TestFetchOutside(t *testing.T) {
	if os.Getenv("FIND") == "" {
		t.Skip()
	}
	y := YouTubeMusic{Program: &Program{Dir: t.TempDir()}}
	want := Song{Title: "Carefree", Artists: []string{"Kevin MacLeod"}, Seconds: 205}
	l, _, err := y.Search(context.Background(), "Carefree Kevin MacLeod", "")
	if err != nil {
		t.Fatal(err)
	}
	one, next, err := y.Search(context.Background(), "Kevin MacLeod", "")
	two, _, again := y.Search(context.Background(), "Kevin MacLeod", next)
	if err != nil || again != nil || next == "" || len(two) < 10 || one[0].ID == two[0].ID {
		t.Error("the second page", len(one), len(two), next == "", err, again)
	}
	i, sure := Best(want, l)
	if i < 0 {
		t.Fatal(l)
	}
	file, err := y.Fetch(context.Background(), l[i].ID, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(file)
	t.Logf("%.2f %+v -> %s, %d kB", sure, l[i], filepath.Base(file), fi.Size()>>10)
	if fi.Size() < 1<<20 {
		t.Error("too small")
	}
}
