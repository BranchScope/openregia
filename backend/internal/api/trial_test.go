package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// tryout is the whole API with an empty database of its own and one station. Like trial in internal/core, it needs TEST_DATABASE_URL.
type tryout struct {
	t    *testing.T
	s    *Server
	app  *core.App
	st   *model.Station
	head http.Header // of the last answer
}

func newTryout(t *testing.T) *tryout {
	t.Helper()
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		t.Skip("no TEST_DATABASE_URL")
	}
	server, _, err := core.OpenDB(core.Config{DatabaseURL: address, DataDir: t.TempDir(), KeyDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	name := "trial_" + strings.ToLower(core.HashToken(core.Token(16)))[:12]
	if err := server.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	before, query, _ := strings.Cut(address, "?")
	a, err := core.New(core.Config{DatabaseURL: before[:strings.LastIndex(before, "/")+1] + name + "?" + query, DataDir: t.TempDir(), KeyDir: t.TempDir(), CertDir: t.TempDir(), LocalesDir: "../../../locales", SetupCode: "off", DisableEngines: true, HarborBase: 10000})
	t.Cleanup(func() {
		if a != nil {
			a.Stop()
			if db, err := a.DB.DB(); err == nil {
				db.Close()
			}
		}
		server.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		if db, err := server.DB(); err == nil {
			db.Close()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	st := &model.Station{Name: "Trial", IsEnabled: true, Timezone: "Europe/Rome", Broadcast: model.DefaultBroadcast()}
	if err := a.CreateStation(st); err != nil {
		t.Fatal(err)
	}
	return &tryout{t: t, s: New(a), app: a, st: st}
}

func (x *tryout) role(name string, global []string, actions ...string) model.Role {
	x.t.Helper()
	r := model.Role{Name: name, Global: append([]string{}, global...)}
	if len(actions) > 0 {
		r.Permissions = []model.RolePermission{{StationID: x.st.ID, Actions: actions}}
	}
	if err := x.app.DB.Create(&r).Error; err != nil {
		x.t.Fatal(err)
	}
	return r
}

func (x *tryout) super() (r model.Role) {
	x.app.DB.Where("is_super").First(&r)
	return r
}

// person is somebody with an account, for ever or for as long as until says.
func (x *tryout) person(name string, until *time.Time, roles ...model.Role) uint {
	x.t.Helper()
	u := model.User{Name: name, Email: name + "@example.com", Roles: roles}
	if until != nil {
		u.Access = map[uint]model.Stay{}
		for _, r := range roles {
			u.Access[r.ID] = model.Stay{Until: until}
		}
	}
	if err := x.app.DB.Omit("Roles.*").Create(&u).Error; err != nil {
		x.t.Fatal(err)
	}
	return u.ID
}

func (x *tryout) user(id uint) *model.User {
	x.t.Helper()
	u, err := x.app.UserByID(id)
	if err != nil {
		x.t.Fatal(err)
	}
	return u
}

// does is a request of somebody who is signed in. It gives the status and what the answer says, in short.
func (x *tryout) does(who uint, method, path string, body any) (int, string) {
	x.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequestWithContext(context.WithValue(context.Background(), asUser{}, x.user(who)), method, path, strings.NewReader(string(b)))
	w := httptest.NewRecorder()
	x.s.ServeHTTP(w, r)
	x.head = w.Header()
	return w.Code, i18n.Show("en", w.Body.String())
}

// must is does for what has to work. It gives the number of the change.
func (x *tryout) must(who uint, method, path string, body any) string {
	x.t.Helper()
	if code, said := x.does(who, method, path, body); code != http.StatusOK {
		x.t.Fatalf("%s %s: %d %s", method, path, code, said)
	}
	return x.head.Get("X-Change")
}

// answers is the yes of a second person, who came in from the sign-in page.
func (x *tryout) answers(who uint, ask uint, yes bool) (int, string) {
	x.t.Helper()
	token, err := x.app.NewSession(x.user(who), "192.0.2.1", "test", true)
	if err != nil {
		x.t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]bool{"yes": yes})
	r := httptest.NewRequest("POST", "/api/two-yeses/"+itoa(ask), strings.NewReader(string(b)))
	r.AddCookie(&http.Cookie{Name: cookieName, Value: token})
	r.Header.Set("X-OpenRegia", "1")
	w := httptest.NewRecorder()
	x.s.ServeHTTP(w, r)
	return w.Code, i18n.Show("en", w.Body.String())
}
