package core

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOutside(t *testing.T) {
	a := &App{appState: &appState{Cfg: Config{HTTPAddr: ":8080", StreamAddr: ":8000"}}}
	for u, ok := range map[string]bool{
		"http://127.0.0.1:6010/internal": false, "http://localhost:6010": false, "http://[::1]:6010": false, "http://[::ffff:127.0.0.1]:6010": false, "http://0.0.0.0:6010": false, "http://127.9.9.9": false,
		"http://169.254.169.254/latest/meta-data": false, "http://[fd00:ec2::254]/": false, "http://[fe80::1]/": false, "http://224.0.0.1": false, "rtmp://127.0.0.1/live": false, "nonsense": false,
		"http://127.0.0.1:8000/other/radio.mp3": true, "http://localhost:8080/listen/a/b": true, "http://192.168.1.20:8000/x": true, "http://10.0.0.3": true, "https://203.0.113.7/x": true,
		"http://nowhere.invalid/x": true,
	} {
		if err := a.CheckAddress(u); (err == nil) != ok {
			t.Errorf("%s: %v", u, err)
		}
	}

	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer inside.Close()
	far := a.outside(3 * time.Second)
	if res, err := far.Get(inside.URL); err == nil {
		t.Error("it went inside:", res.Status)
	} else if e := Explain(err); e == "" || e == err.Error() {
		t.Error("not explained:", e)
	}
	_, port, _ := net.SplitHostPort(inside.Listener.Addr().String())
	a.Cfg.StreamAddr = ":" + port
	res, err := far.Get(inside.URL)
	if err != nil {
		t.Fatal("a port open to everyone:", err)
	}
	res.Body.Close()
}
