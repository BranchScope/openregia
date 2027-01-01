package core

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"openregia/internal/model"
)

// A notice is written once: when Telegram does not answer it is sent again, and when it says no it is not.
func TestNoticesOnTelegram(t *testing.T) {
	a, _ := trial(t)
	var mu sync.Mutex
	var codes []int
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		code := http.StatusOK
		if asked < len(codes) {
			code = codes[asked]
		}
		asked++
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"ok": %t, "result": {}}`, code == http.StatusOK)
	}))
	defer s.Close()
	defer func(api string, again []time.Duration) { telegramAPI, tellAgain = api, again }(telegramAPI, tellAgain)
	telegramAPI, tellAgain = s.URL, []time.Duration{time.Millisecond, time.Millisecond}
	if err := putRow(a.DB, "telegram", Bot{Token: "1:x"}); err != nil {
		t.Fatal(err)
	}
	var admin model.Role
	a.DB.Where("is_super").First(&admin)
	u := &model.User{Name: "Ann", Email: "ann@example.com", Roles: []model.Role{admin}}
	if err := a.DB.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.DB.Create(&model.TelegramChat{ChatID: 7, UserID: u.ID, Alerts: true}).Error; err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		codes []int
		want  int
	}{{nil, 1}, {[]int{502, 429}, 3}, {[]int{400}, 1}, {[]int{500, 500, 500, 500}, 3}} {
		mu.Lock()
		codes, asked = x.codes, 0
		mu.Unlock()
		a.Tell(0, "logs", func(string) string { return "the disk is full" })
		time.Sleep(300 * time.Millisecond)
		mu.Lock()
		if asked != x.want {
			t.Errorf("answers %v: written %d times, not %d", x.codes, asked, x.want)
		}
		mu.Unlock()
	}
}
