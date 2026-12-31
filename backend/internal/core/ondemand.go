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
			out[st.ShortName+"/"+m.Name] = e.lazy(st, m.Format)
		}
	}
	return out
}

func (e *Engine) lazy(st *model.Station, format string) *stream.Lazy {
	key := st.ShortName + "/" + masterMount
	return &stream.Lazy{Format: format, Encode: stream.Encode, Reserve: st.Broadcast.ListenBuffer, Master: func() *stream.Mount { return e.app.Hub.Mount(key) }}
}

// syncHLS prepares the automatic quality for when somebody asks for it. nil: Liquidsoap makes it all the time.
func (e *Engine) syncHLS(st *model.Station) {
	var want *stream.HLS
	if st.IsEnabled && st.OwnHLS() {
		var qs []model.HlsStream
		e.app.DB.Where("station_id = ?", e.id).Order("bitrate").Find(&qs)
		want = &stream.HLS{Lazy: e.lazy(st, "aac"), Seconds: max(st.Broadcast.HLSSegment, 2), List: max(st.Broadcast.HLSSegments, 3), Key: st.ShortName, Low: st.Broadcast.LowDelay}
		for _, q := range qs {
			want.Qualities = append(want.Qualities, stream.Quality{Name: q.Name, Kbps: q.Bitrate})
		}
	}
	old := e.hls.Load()
	if old != nil && want != nil && old.Key == want.Key && old.Seconds == want.Seconds && old.List == want.List && old.Low == want.Low && slices.Equal(old.Qualities, want.Qualities) {
		return // whoever listens is left alone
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

// lazyHLS is the automatic quality made here, if this is how the station is running.
func (e *Engine) lazyHLS() *stream.HLS {
	if !e.ownHLS.Load() {
		return nil
	}
	return e.hls.Load()
}
