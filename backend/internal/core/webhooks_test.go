package core

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/model"
)

func senders() *App {
	a := &App{appState: &appState{far: &http.Client{}}}
	a.settings.Store(&Settings{Locale: "en"})
	return a
}

// A message that gets lost on the way has to say so, and one that may have arrived is not sent twice.
func TestWebhookRedirects(t *testing.T) {
	a := senders()
	var got atomic.Value
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/moved/", http.StatusMovedPermanently)
		case "/taken": // some services take the message, and then show another page
			n.Add(1)
			http.Redirect(w, r, "/thanks", http.StatusFound)
		case "/kept":
			http.Redirect(w, r, "/here", http.StatusPermanentRedirect)
		case "/slow":
			n.Add(1)
			time.Sleep(700 * time.Millisecond)
		default:
			got.Store(r.Method + " " + string(b))
		}
	}))
	defer srv.Close()
	if err := a.do("POST", srv.URL+"/moved", "", strings.NewReader("hello"), nil, nil); err == nil || strings.Contains(err.Error(), "moved/") {
		t.Errorf("the message got lost: %v, %v", err, got.Load())
	}
	if err := a.do("POST", srv.URL+"/kept", "", strings.NewReader("hello"), nil, nil); err != nil || got.Load() != "POST hello" {
		t.Error(err, got.Load())
	}
	if err := a.do("POST", srv.URL+"/taken", "", strings.NewReader("hello"), nil, nil); err != nil || n.Load() != 1 {
		t.Error(err, n.Load())
	}
	defer func(was, pause time.Duration) { hookWait, hookPause = was, pause }(hookWait, hookPause)
	hookWait, hookPause = 300*time.Millisecond, 0
	h := &model.Webhook{Type: "generic", Config: map[string]string{"url": srv.URL + "/slow"}}
	n.Store(0)
	if err := a.deliver(h, webhookType("generic"), "song_changed", &NowPlaying{}); err == nil || n.Load() != 1 {
		t.Errorf("a slow service got it %d times: %v", n.Load(), err)
	}
}

// With many listeners the round of a minute has to be over within the minute.
func TestSeveral(t *testing.T) {
	list := make([]int, 300)
	var most, now atomic.Int32
	began := time.Now()
	if err := several(list, func(int) error {
		most.Store(max(most.Load(), now.Add(1)))
		defer now.Add(-1)
		time.Sleep(10 * time.Millisecond)
		return nil
	}); err != nil || time.Since(began) > 1500*time.Millisecond || most.Load() > 10 {
		t.Errorf("%v, %v, %d together", err, time.Since(began), most.Load())
	}
	var n atomic.Int32
	if err := several(list, func(int) error { n.Add(1); return errors.New("no") }); err == nil || n.Load() > 10 {
		t.Errorf("%v: it insisted %d times", err, n.Load())
	}
}

// What tells one story goes out in its order, even if the first one takes longer. The rest waits for nobody.
func TestInOrder(t *testing.T) {
	var o inOrder
	var mu sync.Mutex
	var wg sync.WaitGroup
	var got []int
	for i := range 20 {
		wait, done := o.take(storyOf(7, []string{"station_offline", "station_online"}[i%2]))
		wg.Go(func() {
			defer done()
			<-wait
			time.Sleep(time.Duration(20-i) * time.Millisecond / 4)
			mu.Lock()
			defer mu.Unlock()
			got = append(got, i)
		})
	}
	for _, other := range []string{storyOf(8, "station_online"), storyOf(7, "live_connect"), storyOf(7, "message")} {
		wait, done := o.take(other)
		select {
		case <-wait:
		case <-time.After(time.Second):
			t.Errorf("%q waits for something that is not its business", other)
		}
		done()
	}
	wg.Wait()
	if !slices.IsSorted(got) || len(got) != 20 || len(o.last) != 0 {
		t.Errorf("%v, %d left", got, len(o.last))
	}
}

func TestTurns(t *testing.T) {
	var q hookTurns
	var most, now, out atomic.Int32
	var wg sync.WaitGroup
	for range 3000 {
		wg.Go(func() {
			done, ok := q.turn(7, false)
			if !ok {
				out.Add(1)
				return
			}
			defer done()
			most.Store(max(most.Load(), now.Add(1)))
			time.Sleep(time.Millisecond)
			now.Add(-1)
		})
	}
	wg.Wait()
	if most.Load() > hooksTogether || len(q.by) != 0 {
		t.Errorf("%d together, %d left", most.Load(), len(q.by))
	}
	done, _ := q.turn(7, true)
	if _, ok := q.turn(7, true); ok {
		t.Error("two rounds of the same minute together")
	}
	if _, ok := q.turn(8, true); !ok {
		t.Error("another one has nothing to do with it")
	}
	done()
	if _, ok := q.turn(7, true); !ok {
		t.Error("the next minute")
	}
}

// post is a mail server. It refuses who does not say where it writes from and who is called "gone", and hangs up rudely when asked to.
func post(t *testing.T, rude bool) (port int, mails func() []string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var got []string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				fmt.Fprint(c, "220 hello\r\n")
				to, r := "", bufio.NewScanner(c)
				for r.Scan() {
					switch s := r.Text(); {
					case (strings.HasPrefix(s, "EHLO") || strings.HasPrefix(s, "HELO")) && !strings.Contains(s, "."):
						fmt.Fprint(c, "504 need a complete name\r\n")
					case strings.HasPrefix(s, "RCPT") && strings.Contains(s, "gone"):
						fmt.Fprint(c, "550 no such user\r\n")
					case strings.HasPrefix(s, "RCPT"):
						to += s[len("RCPT TO:"):]
						fmt.Fprint(c, "250 ok\r\n")
					case s == "DATA":
						fmt.Fprint(c, "354 go\r\n")
						for r.Scan() && r.Text() != "." {
						}
						mu.Lock()
						got = append(got, to)
						mu.Unlock()
						fmt.Fprint(c, "250 taken\r\n")
					case s == "QUIT":
						if !rude {
							fmt.Fprint(c, "221 bye\r\n")
						}
						return
					default:
						fmt.Fprint(c, "250 ok\r\n")
					}
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() []string { mu.Lock(); defer mu.Unlock(); return got }
}

func TestMail(t *testing.T) {
	defer func(was time.Duration) { hookPause = was }(hookPause)
	hookPause = 0
	send := func(rude bool, to string) ([]string, error) {
		a := senders()
		port, mails := post(t, rude)
		a.settings.Store(&Settings{Locale: "en", SMTPHost: "127.0.0.1", SMTPPort: port, SMTPFrom: "radio@example.com"})
		err := a.deliver(&model.Webhook{Type: "email", Config: map[string]string{"to": to, "subject": "Città", "message": "x"}}, webhookType("email"), "song_changed", &NowPlaying{})
		return mails(), err
	}
	if got, err := send(false, "a@example.com, gone@example.com, b@example.com"); err == nil || len(got) != 1 || got[0] != "<a@example.com><b@example.com>" {
		t.Errorf("one address that does not exist: %q, %v", got, err)
	}
	if got, err := send(false, "gone@example.com"); err == nil || len(got) != 0 {
		t.Errorf("nobody: %q, %v", got, err)
	}
	if got, err := send(true, "a@example.com"); err != nil || len(got) != 1 {
		t.Errorf("a server that hangs up once it has the mail: %q, %v", got, err)
	}
}
