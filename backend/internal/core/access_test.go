package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

// person has some roles, each until an hour from now: 0 is for ever, and a negative one is over.
func person(t *testing.T, until map[uint]int, roles ...model.Role) *model.User {
	t.Helper()
	u := &model.User{ID: 1, Roles: roles, Access: map[uint]model.Stay{}}
	for id, h := range until {
		end := time.Now().Add(time.Duration(h) * time.Hour)
		u.Access[id] = model.Stay{Until: &end}
	}
	if err := u.AfterFind(nil); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestRolesWithAnEnd(t *testing.T) {
	super := model.Role{ID: 1, IsSuper: true}
	music := model.Role{ID: 2, Permissions: []model.RolePermission{{StationID: 7, Actions: []string{"view", "media"}}}}
	people := model.Role{ID: 3, Global: []string{"users"}}

	if u := person(t, map[uint]int{1: -1}, super, music); IsSuper(u) || !CanStation(u, 7, "media") || len(u.Given) != 2 {
		t.Error("a role that is over still counts, or took the other with it")
	}
	if u := person(t, map[uint]int{1: 2}, super); !IsSuper(u) || IsSuper(u.Lasts(nil)) {
		t.Error("a role that has an end goes on for ever")
	}
	u := person(t, map[uint]int{2: 5}, music, people)
	for _, x := range []struct {
		until int // 0: for ever
		want  bool
	}{{3, true}, {6, false}, {0, false}} {
		times := map[uint]model.Stay{}
		if x.until > 0 {
			end := time.Now().Add(time.Duration(x.until) * time.Hour)
			times[2] = model.Stay{Until: &end}
		}
		if got := CoversFor(u, []model.Role{music}, times); got != x.want {
			t.Errorf("who has 5 hours gives %d: %v", x.until, got)
		}
	}
	if CoversFor(u, []model.Role{super}, nil) {
		t.Error("who is no administrator makes one")
	}
}

func TestWhoIsTheSecond(t *testing.T) {
	music := model.Role{ID: 2, Permissions: []model.RolePermission{{StationID: 7, Actions: []string{"media"}}}}
	super := model.Role{ID: 1, IsSuper: true}
	for _, x := range []struct {
		name string
		id   uint
		role model.Role
		ask  model.TwoAsk
		want bool
	}{
		{"who asked", 1, super, model.TwoAsk{Kind: "tracks", StationID: 7, Access: "station:media", UserID: 1}, false},
		{"the same permission", 2, music, model.TwoAsk{Kind: "tracks", StationID: 7, Access: "station:media", UserID: 1}, true},
		{"another station", 2, music, model.TwoAsk{Kind: "tracks", StationID: 8, Access: "station:media", UserID: 1}, false},
		{"administrators are for administrators", 2, music, model.TwoAsk{Kind: "admins", Access: "station:media", StationID: 7, UserID: 1}, false},
		{"the rules of the server too", 2, music, model.TwoAsk{Kind: "rules", Access: "station:media", UserID: 1}, false},
		{"another administrator", 2, super, model.TwoAsk{Kind: "restore", Access: "super", UserID: 1}, true},
	} {
		if got := second(&model.User{ID: x.id, Roles: []model.Role{x.role}}, &x.ask); got != x.want {
			t.Errorf("%s: %v", x.name, got)
		}
	}
}
