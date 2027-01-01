package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"openregia/internal/core"
	"openregia/internal/model"
)

// A database that does not answer for a moment is not somebody without an account: on the sign-in page, the show of who is live
// from the browser would be over.
func TestDatabaseAway(t *testing.T) {
	schema.RegisterSerializer("secret", schema.JSONSerializer{})
	db, err := gorm.Open(postgres.Open("host=127.0.0.1 port=1 user=x dbname=x sslmode=disable connect_timeout=1"), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{app: &core.App{DB: db}}
	ask := func(access string, change func(*http.Request)) error {
		r := httptest.NewRequest("GET", "/api/x", nil)
		change(r)
		return s.authorize(&Ctx{W: httptest.NewRecorder(), R: r, S: s, App: s.app, DB: db}, access)
	}
	cookie := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookieName, Value: "x"}) }
	for name, err := range map[string]error{
		"cookie": ask("user", cookie),
		"key":    ask("user", func(r *http.Request) { r.Header.Set("X-API-Key", "a:b") }),
		"station": ask("station:view", func(r *http.Request) {
			*r = *r.WithContext(context.WithValue(r.Context(), asUser{}, &model.User{ID: 1}))
			r.SetPathValue("station", "demo")
		}),
	} {
		var e *Error
		if err == nil || errors.As(err, &e) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ask("public", cookie); err != nil {
		t.Errorf("the public page needs no account: %v", err)
	}
	if err := ask("user", func(*http.Request) {}); err != errAuth {
		t.Errorf("without an account: %v", err)
	}
}
