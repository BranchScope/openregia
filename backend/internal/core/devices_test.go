package core

import (
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestKindFor(t *testing.T) {
	for _, x := range []struct {
		station      uint
		action, want string
	}{{1, "broadcast", "air"}, {1, "studio", "messages"}, {1, "media", "approve"}, {1, "playlists", "approve"}, {1, "view", "station"}, {1, "profile", "station"}, {1, "streamers", "team"}, {1, "reports", "numbers"}, {0, "logs", "server"}, {1, "something", "station"}} {
		if got := kindFor(x.station, x.action); got != x.want {
			t.Errorf("%d %s: %s, not %s", x.station, x.action, got, x.want)
		}
	}
}

func TestWants(t *testing.T) {
	dj := &model.User{ID: 7, Roles: []model.Role{{Permissions: []model.RolePermission{{StationID: 1, Actions: []string{"studio"}}}}}}
	none := &model.DeviceChoice{}
	for _, x := range []struct {
		what string
		c    *model.DeviceChoice
		n    TeamNews
		want bool
	}{
		{"what they may do", none, TeamNews{Station: 1, Kind: "guests", Action: "studio"}, true},
		{"another station", none, TeamNews{Station: 2, Kind: "guests", Action: "studio"}, false},
		{"what they may not do", none, TeamNews{Station: 1, Kind: "requests", Action: "broadcast"}, false},
		{"the server", none, TeamNews{Kind: "server", Action: "logs"}, false},
		{"a kind they turned off", &model.DeviceChoice{Off: []string{"guests"}}, TeamNews{Station: 1, Kind: "guests", Action: "studio"}, false},
		{"a silent station", &model.DeviceChoice{Stations: []uint{1}}, TeamNews{Station: 1, Kind: "guests", Action: "studio"}, false},
		{"only for them", none, TeamNews{Station: 1, Kind: "team", User: 7}, true},
		{"only for somebody else", none, TeamNews{Station: 1, Kind: "team", User: 8}, false},
	} {
		if got := wants(dj, x.c, &x.n); got != x.want {
			t.Errorf("%s: %v", x.what, got)
		}
	}
}

func TestKindsHavePages(t *testing.T) {
	seen := []string{}
	for _, k := range DeviceKinds {
		if slices.Contains(seen, k.ID) || len(k.actions) == 0 {
			t.Errorf("%+v", k)
		}
		seen = append(seen, k.ID)
	}
}
