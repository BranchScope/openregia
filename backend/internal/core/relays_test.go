package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/stream"
)

// A radio that is relayed stops, and its server keeps the connection: it must be called again, or the address stays mute for good.
func TestRelayGoesMute(t *testing.T) {
	relayMute = 300 * time.Millisecond
	defer func() { relayMute = 20 * time.Second }()
	var talking atomic.Bool
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; talking.Load() && i < 10; i++ { // for longer than it may be mute
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(make([]byte, 8192))
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		<-r.Context().Done()
	}))
	defer far.Close()
	_, port, _ := net.SplitHostPort(far.Listener.Addr().String())
	a := &App{appState: &appState{Cfg: Config{StreamAddr: ":" + port}, Hub: stream.NewHub()}}
	a.farOff = a.outside(0)
	a.Hub.Sync(1, map[string]int{"demo/relay": 128})
	for _, talks := range []bool{false, true} {
		talking.Store(talks)
		began, done := time.Now(), make(chan error)
		go func() { done <- a.pullOnce(context.Background(), "demo/relay", far.URL) }()
		select {
		case <-done:
			if took := time.Since(began); talks && took < 800*time.Millisecond {
				t.Errorf("left after %s, while it was still talking", took)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("it still waits (the other side had begun: %v)", talks)
		}
	}
}
