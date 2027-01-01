package find

import "testing"

func FuzzPages(f *testing.F) {
	f.Add([]byte(`{"contents":{"a":[{"musicResponsiveListItemRenderer":{"flexColumns":[{}]}}]}}`))
	f.Add([]byte(`<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{}}}</script>`))
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = parse(b); _, _ = spotifyList(b); _, _, _ = youtubeSongs(b) })
}
