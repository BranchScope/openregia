package core

import (
	"time"

	"openregia/internal/model"
	"openregia/internal/video"
)

// Watch counts somebody whose device draws the video of the public page, until done is called.
func (e *Engine) Watch() (v *video.Engine, done func()) {
	e.watchers.Add(1)
	e.SyncVideo()
	return e.video.Load(), func() {
		e.watchedAt.Store(time.Now().UnixMilli())
		e.watchers.Add(-1)
	}
}

// watched tells whether to follow the sound for them. It goes on for a while after the last one leaves: they may come back.
func (e *Engine) watched(st *model.Station) bool {
	return st.Video.OnDevice() && st.EnablePublicPage && (e.watchers.Load() > 0 || time.Since(time.UnixMilli(e.watchedAt.Load())) < 30*time.Second)
}
