package core

import (
	"slices"

	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// Encoding on demand: Liquidsoap hands over only the sound before any encoder, and each address has an encoder of its own while
// somebody listens. See internal/stream/lazy.go.

// onDemand returns the streams that are encoded only while somebody listens.
func (e *Engine) onDemand(st *model.Station, mounts []model.Mount) map[string]*stream.Lazy {
	out := map[string]*stream.Lazy{}
	for _, m := range mounts {
		if liq.OnDemand(st, &m) {
			out[st.ShortName+"/"+m.Name] = e.lazy(st, m.Format, mountID(&m))
		}
	}
	return out
}

func (e *Engine) lazy(st *model.Station, format, sound string) *stream.Lazy {
	key := st.ShortName + "/" + masterMount
	return &stream.Lazy{Format: format, Encode: stream.Encode, Reserve: st.Broadcast.ListenBuffer, Own: e.own(sound), Master: func() *stream.Mount { return e.app.Hub.Mount(key) }}
}

// asideFor is how many seconds a phone stays behind, to have something to play in a tunnel.
const asideFor = 60

// syncHLS prepares the automatic quality.
func (e *Engine) syncHLS(st *model.Station) {
	var want *stream.HLS
	if st.IsEnabled && st.EnableHLS {
		var qs []model.HlsStream
		e.app.DB.Where("station_id = ?", e.id).Order("bitrate").Find(&qs)
		want = &stream.HLS{Lazy: e.lazy(st, "aac", liq.OwnHLS), Seconds: max(st.Broadcast.HLSSegment, 2), List: max(st.Broadcast.HLSSegments, 3), Key: st.ShortName, Low: st.Broadcast.LowDelay, Always: !st.Broadcast.OnDemand() && !st.Broadcast.LowDelay}
		if st.Broadcast.Aside {
			want.Aside = asideFor
		}
		for _, q := range qs {
			want.Qualities = append(want.Qualities, stream.Quality{Name: q.Name, Kbps: q.Bitrate})
		}
	}
	old := e.hls.Load()
	if old != nil && want != nil && old.Key == want.Key && old.Seconds == want.Seconds && old.List == want.List && old.Low == want.Low && old.Always == want.Always && old.Aside == want.Aside && old.Lazy.Own == want.Lazy.Own && slices.Equal(old.Qualities, want.Qualities) {
		return // whoever listens is left alone
	}
	if old != nil && want != nil && old.Key == want.Key {
		want.Inherit(old)
	}
	e.hls.Store(want)
	if old != nil {
		old.Stop()
	}
	if m := e.app.Hub.Mount(st.ShortName + "/" + masterMount); m != nil {
		keep := 0.0
		if want != nil {
			keep = want.Reserve()
		}
		m.Keep(keep)
	}
}
