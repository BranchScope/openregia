package core

import (
	"time"

	"openregia/internal/model"
	"openregia/internal/video"
)

// Watch counts somebody whose device draws the video of the public page, until done is called. With whole it cannot
// show a camera, which few browsers cannot: while one is on, they watch the video of this server.
func (e *Engine) Watch(whole bool) (v *video.Engine, done func()) {
	e.watchers.Add(1)
	if whole {
		e.wholes.Add(1)
	}
	e.SyncVideo()
	return e.video.Load(), func() {
		e.watchedAt.Store(time.Now().UnixMilli())
		e.watchers.Add(-1)
		if whole {
			e.wholes.Add(-1)
		}
	}
}

// watched tells whether to follow the sound for them. It goes on for a while after the last one leaves: they may come back.
func (e *Engine) watched(st *model.Station) bool {
	return st.Video.OnDevice() && st.EnablePublicPage && (e.watchers.Load() > 0 || time.Since(time.UnixMilli(e.watchedAt.Load())) < 30*time.Second)
}

// Camera is the one of the host who is live, nil without.
func (e *Engine) Camera() *video.Camera {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	return e.camera
}

// pageHere tells whether the video of the public page is ready on this server. When it is drawn by the devices, that
// happens only while a camera is on, for those that cannot show it.
func (e *Engine) pageHere(st *model.Station) bool {
	if st.Video.FromServer() {
		return true
	}
	v := e.video.Load()
	return st.Video.OnDevice() && v != nil && v.States()[pageVideo].Status == video.OnAir
}
