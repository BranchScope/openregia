package api

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/model"
)

// Many small deletions at once are many tracks too: together they stay under the number that takes a second person.
func TestTallyOfManyAtOnce(t *testing.T) {
	for range 2000 {
		var l tally
		var gone atomic.Int64
		var all sync.WaitGroup
		start := make(chan struct{})
		for range 16 {
			all.Go(func() {
				<-start
				if l.take("1-1", 10, 50) {
					gone.Add(10)
				}
			})
		}
		close(start)
		all.Wait()
		if n := gone.Load(); n != 40 {
			t.Fatalf("%d tracks went away with one yes, where 50 take two", n)
		}
		if l.take("1-1", 10, 50) || !l.take("2-1", 10, 50) {
			t.Fatal("each person has a count of their own")
		}
	}
}

// Who takes the permission away from the only other person who could say yes is not free to go on alone: for as long as an account
// that they made is not a second person either.
func TestNobodyMakesThemselvesAlone(t *testing.T) {
	x := newTryout(t)
	db := x.app.DB
	boss := x.person("boss", nil, x.super())
	role := x.role("stations", []string{"stations"})
	if err := db.Save(&model.TwoRule{StationID: x.st.ID, Kinds: []string{"station"}, Many: 50}).Error; err != nil {
		t.Fatal(err)
	}
	var bob uint
	account := func() string { return fmt.Sprint("/api/users/", bob) }
	remove := func() (int, string) {
		return x.does(boss, "DELETE", fmt.Sprintf("/api/stations/%d?confirm=%s", x.st.ID, x.st.ShortName), nil)
	}
	back := func() { // as it was at the beginning, without a trace
		t.Helper()
		for _, q := range []string{"DELETE FROM users WHERE name LIKE 'bob%'", "DELETE FROM roles WHERE name = 'stations'", "DELETE FROM openregia_undo", "DELETE FROM two_asks", "DELETE FROM audit_logs"} {
			if err := db.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
		role = x.role("stations", []string{"stations"})
		bob = x.person("bob", nil, role)
	}
	soon := func(d time.Duration) map[string]any {
		return map[string]any{"role_ids": []uint{role.ID}, "access": map[uint]model.Stay{role.ID: {Until: new(time.Now().Add(d))}}}
	}
	for what, do := range map[string]func(){
		"the role is taken away": func() { x.must(boss, "PUT", account(), map[string]any{"role_ids": []uint{}}) },
		"the account is deleted": func() { x.must(boss, "DELETE", account(), nil) },
		"the role can do less": func() {
			x.must(boss, "PUT", fmt.Sprint("/api/roles/", role.ID), map[string]any{"name": "stations", "global": []string{}})
		},
		"the role is deleted":                             func() { x.must(boss, "DELETE", fmt.Sprint("/api/roles/", role.ID), nil) },
		"the role has an end":                             func() { x.must(boss, "PUT", account(), soon(100*time.Millisecond)); time.Sleep(150 * time.Millisecond) },
		"first an end, then an account that is not there": func() { x.must(boss, "PUT", account(), soon(time.Hour)); x.must(boss, "DELETE", account(), nil) },
		"a change is put back": func() {
			x.must(boss, "PUT", account(), map[string]any{"role_ids": []uint{}})
			change := x.must(boss, "PUT", account(), map[string]any{"role_ids": []uint{role.ID}})
			x.must(boss, "POST", "/api/changes/"+change+"/undo", nil)
		},
		"by an account that the boss made": func() {
			now := time.Now()
			sock := x.person("bob's friend", nil, x.super())
			db.Model(&model.User{}).Where("id = ?", sock).Updates(map[string]any{"set_by": boss, "set_at": now})
			x.must(sock, "PUT", account(), map[string]any{"role_ids": []uint{}})
			db.Delete(&model.User{}, sock)
		},
		"by an account that the boss made and then deleted": func() {
			sock := x.person("bob's brother", nil, x.super())
			db.Model(&model.User{}).Where("id = ?", sock).Updates(map[string]any{"set_by": boss, "set_at": time.Now()})
			x.must(sock, "PUT", account(), map[string]any{"role_ids": []uint{}})
			x.must(boss, "DELETE", fmt.Sprint("/api/users/", sock), nil)
		},
		"then the key of the server is changed": func() {
			x.must(boss, "PUT", account(), map[string]any{"role_ids": []uint{}})
			if _, err := x.app.ChangeKey(); err != nil {
				t.Fatal(err)
			}
			if _, err := x.app.ChangeKey(); err != nil { // twice is no way around either
				t.Fatal(err)
			}
		},
	} {
		back()
		if code, said := remove(); code != 202 {
			t.Fatalf("%s: with bob it does not wait: %d %s", what, code, said)
		}
		do()
		if code, said := remove(); code != 400 {
			t.Errorf("%s: then it is done alone: %d %s", what, code, said)
		} else if !strings.Contains(said, "7 days") || !strings.Contains(said, "one-yes") {
			t.Errorf("%s: it does not say why, for how long and how to get out of it: %s", what, said)
		}
	}

	// It is not a lock: what the boss did not do does not count, and after some days what they did does not either.
	other := func(name string) string {
		st := &model.Station{Name: name, IsEnabled: true, Timezone: "Europe/Rome", Broadcast: model.DefaultBroadcast()}
		if err := x.app.CreateStation(st); err != nil {
			t.Fatal(err)
		}
		db.Save(&model.TwoRule{StationID: st.ID, Kinds: []string{"station"}, Many: 50})
		return fmt.Sprintf("/api/stations/%d?confirm=%s", st.ID, st.ShortName)
	}
	back()
	x.must(boss, "PUT", account(), map[string]any{"name": "bobby"})
	x.must(boss, "PUT", fmt.Sprint("/api/roles/", role.ID), map[string]any{"name": "stations", "global": []string{"stations", "logs"}})
	db.Exec("DELETE FROM user_roles WHERE user_id = ?", bob)
	if code, said := x.does(boss, "DELETE", other("One"), nil); code != 200 {
		t.Errorf("bob went away by himself: %d %s", code, said)
	}
	old := time.Now().AddDate(0, 0, -30)
	for name, leave := range map[string]func(){
		"bob stepped down, and his empty account was deleted": func() {
			x.must(bob, "PUT", account(), map[string]any{"role_ids": []uint{}})
			x.must(boss, "DELETE", account(), nil)
		},
		"somebody else did it, and then left": func() {
			pat := x.person("bob's boss", nil, x.super())
			db.Model(&model.User{}).Where("id = ?", pat).Updates(map[string]any{"set_by": boss, "set_at": old})
			x.must(pat, "PUT", account(), map[string]any{"role_ids": []uint{}})
			x.must(pat, "PUT", fmt.Sprint("/api/users/", pat), map[string]any{"role_ids": []uint{}})
			x.must(boss, "DELETE", fmt.Sprint("/api/users/", pat), nil)
		},
	} {
		back()
		db.Model(&model.Role{ID: role.ID}).Select("global").Updates(&model.Role{Global: []string{"stations", "users"}})
		db.Model(&model.User{}).Where("id = ?", bob).Updates(map[string]any{"set_by": boss, "set_at": old})
		leave()
		if code, said := x.does(boss, "DELETE", other("Left "+name[:4]), nil); code != 200 {
			t.Errorf("%s: %d %s", name, code, said)
		}
	}
	back()
	x.must(boss, "DELETE", account(), nil)
	db.Exec("UPDATE openregia_undo SET change = change - ?", (8 * 24 * time.Hour).Microseconds())
	db.Exec("UPDATE audit_logs SET change = change - ? WHERE change > 0", (8 * 24 * time.Hour).Microseconds())
	if code, said := x.does(boss, "DELETE", other("Two"), nil); code != 200 {
		t.Errorf("after eight days: %d %s", code, said)
	}

	// Nor does what a second person agreed to.
	back()
	db.Save(&model.TwoRule{StationID: 0, Kinds: []string{"station", "admins"}, Many: 50})
	eve := x.person("eve", nil, x.super())
	db.Exec("DELETE FROM user_roles WHERE user_id = ?", bob)
	if code, said := x.does(boss, "DELETE", fmt.Sprint("/api/users/", eve), nil); code != 202 {
		t.Fatal(code, said)
	}
	var ask model.TwoAsk
	db.Where("result = ''").First(&ask)
	if code, said := x.answers(eve, ask.ID, true); code != 200 {
		t.Fatal(code, said)
	}
	if code, said := x.does(boss, "DELETE", other("Three"), nil); code != 200 {
		t.Errorf("eve said yes: %d %s", code, said)
	}
}
