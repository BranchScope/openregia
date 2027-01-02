package api

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// To put back a change gives nobody what the one who does it could not give by hand today: also when it was their own, and they
// could then.
func TestPutBackGivesOnlyWhatOneHas(t *testing.T) {
	x := newTryout(t)
	super := x.super()
	people := x.role("people", []string{"users", "logs"})
	backups := x.role("backups", []string{"backups"})
	music := x.role("music", nil, "view", "media")
	boss := x.person("boss", nil, super)
	offered := func(who uint, change string) bool { // the button in the activity log
		t.Helper()
		var l struct {
			Rows []struct {
				Change  int64 `json:"change"`
				CanUndo bool  `json:"can_undo"`
			} `json:"rows"`
		}
		code, said := x.does(who, "GET", "/api/audit?limit=200", nil)
		if code == 403 { // they do not see that page
			code, said = x.does(who, "GET", fmt.Sprintf("/api/stations/%d/activity?limit=200", x.st.ID), nil)
		}
		if err := json.Unmarshal([]byte(said), &l); code != 200 || err != nil {
			t.Fatal(code, said, err)
		}
		for _, r := range l.Rows {
			if fmt.Sprint(r.Change) == change {
				return r.CanUndo
			}
		}
		t.Fatal("it is not in the log: ", change)
		return false
	}
	no := func(what string, who uint, change string) {
		t.Helper()
		if offered(who, change) {
			t.Errorf("%s: the button is there", what)
		}
		if change == "" {
			t.Fatal(what, "left nothing to put back")
		}
		if code, said := x.does(who, "POST", "/api/changes/"+change+"/undo", map[string]bool{"force": true}); code != 403 {
			t.Errorf("%s: %d %s", what, code, said)
		}
	}
	yes := func(what string, who uint, change string) {
		t.Helper()
		if !offered(who, change) {
			t.Errorf("%s: the button is not there", what)
		}
		if code, said := x.does(who, "POST", "/api/changes/"+change+"/undo", map[string]bool{}); code != 200 || said != "{\"changed\":null}\n" {
			t.Errorf("%s: %d %s", what, code, said)
		}
	}
	edit := func(who uint, id uint, roles ...model.Role) string {
		t.Helper()
		ids := []uint{}
		for _, r := range roles {
			ids = append(ids, r.ID)
		}
		return x.must(who, "PUT", fmt.Sprint("/api/users/", id), map[string]any{"role_ids": ids})
	}
	account := func(id uint) string { return fmt.Sprint("/api/users/", id) }

	// Who was an administrator, and is not any more, had prepared a way back in.
	sly, bob := x.person("sly", nil, super), x.person("bob", nil, super)
	sock, kim := x.person("sock", nil, super), x.person("kim", nil, super)
	prepared := map[string]string{
		"another administrator":               x.must(sly, "DELETE", account(sock), nil),
		"the old address of an administrator": x.must(sly, "PUT", account(kim), map[string]string{"email": "kim2@example.com"}),
		"an administrator again":              edit(sly, bob, music),
		"an administrator themselves":         edit(sly, sly, people, music),
	}
	for what, change := range prepared {
		no(what, sly, change)
	}
	if core.IsSuper(x.user(bob)) || core.IsSuper(x.user(sly)) || x.user(kim).Email != "kim2@example.com" {
		t.Error("something came back")
	}
	x.app.DB.Save(&model.TwoRule{StationID: 0, Kinds: []string{"admins"}, Many: 50})
	no("with two yeses it is not even asked", sly, prepared["an administrator again"])
	x.app.DB.Where("true").Delete(&model.TwoRule{})
	yes("an administrator can", boss, prepared["an administrator again"])
	if !core.IsSuper(x.user(bob)) {
		t.Error("bob is not an administrator again")
	}

	ann := x.person("ann", nil, people, backups, music)
	cat, dan := x.person("cat", nil, backups), x.person("dan", nil, music)
	lent := x.role("lent", []string{"backups"})
	was := edit(ann, cat)
	role := x.must(ann, "PUT", fmt.Sprint("/api/roles/", lent.ID), map[string]any{"name": "lent", "global": []string{}})
	edit(boss, ann, people, music)
	no("a permission that ann had", ann, was)
	no("a role with a permission that ann had", ann, role)
	no("what others did", ann, edit(boss, dan))
	edit(boss, dan, music)

	// What is hers goes on working, also for who can do more than her.
	yes("a mistake of her own", ann, edit(ann, dan))
	if !core.CanStation(x.user(dan), x.st.ID, "media") {
		t.Error("dan does not have it back")
	}
	both := x.role("both", nil, "view")
	edit(boss, bob, super, both)
	yes("a role deleted by mistake", ann, x.must(ann, "DELETE", fmt.Sprint("/api/roles/", both.ID), nil))
	if len(x.user(bob).Roles) != 2 {
		t.Error("bob does not have that role back")
	}
	yes("her own name", ann, x.must(ann, "PUT", account(ann), map[string]string{"name": "Anna"}))

	// Who comes in for a time cannot leave a door open behind.
	until := time.Now().Add(time.Hour)
	tom := x.person("tom", &until, x.role("desk", nil, "view", "streamers", "media", "logs"))
	dj := model.Streamer{StationID: x.st.ID, Username: "dj", DisplayName: "Dj", PasswordHash: "x", IsActive: true}
	if err := x.app.DB.Create(&dj).Error; err != nil {
		t.Fatal(err)
	}
	no("a DJ without an end", tom, x.must(tom, "PUT", fmt.Sprintf("/api/stations/%d/streamers/%d", x.st.ID, dj.ID), map[string]any{"username": "dj", "is_active": true, "ends_at": until.Add(-time.Minute)}))
}

// A station that comes back brings the permissions of its team, also in roles that say more than who deleted it can do.
func TestPutBackAStation(t *testing.T) {
	x := newTryout(t)
	mixed := x.role("mixed", []string{"backups"}, "view", "media")
	pat := x.person("pat", nil, x.role("stations", []string{"stations"}))
	x.person("ann", nil, mixed)
	change := x.must(pat, "DELETE", fmt.Sprintf("/api/stations/%d?confirm=%s", x.st.ID, x.st.ShortName), nil)
	if code, said := x.does(pat, "POST", "/api/changes/"+change+"/undo", nil); code != 200 {
		t.Fatal(code, said)
	}
	var n int64
	if x.app.DB.Model(&model.RolePermission{}).Where("role_id = ? AND station_id = ?", mixed.ID, x.st.ID).Count(&n); n != 1 {
		t.Error("the team has lost it")
	}
}
