package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func TestCleaner(t *testing.T) {
	i18n.Load("../../../locales")
	c := newCleaner([]string{"Night Music", "night", "Zoé Bianchi", "live"})
	for in, want := range map[string]string{
		"dial tcp 203.0.113.7:5432: connect: connection refused":                   "dial tcp [hidden]: connect: connection refused",
		"lookup radio.example.com on 127.0.0.11:53: no such host":                  "lookup [hidden] on [hidden]: no such host",
		"open /var/openregia/media/night/Let It Be.mp3: no such file or directory": "open [hidden]: no such file or directory",
		`Get "https://api.example.com/v1?token=abc123": context deadline exceeded`: "Get [hidden]: context deadline exceeded",
		"the DJ Zoé Bianchi is waiting":                                            "the DJ [hidden] is waiting",
		"Zoé Bianchini":                                                            "[hidden]",
		"alive, not live":                                                          "[hidden], not [hidden]",
		"exit status 1 after 12.5s, 3 frames, 48000 samples":                       "exit status 1 after 12.5s, 3 frames, 48000 samples",
		"call +39 333 1234567 or 3331234567":                                       "call +39 333 [hidden] or [hidden]",
		"key 9f8e7d6c5b4a39281706 and sk_live_abcdef":                              "key [hidden] and [hidden]",
		"[2001:db8::1]:443 timeout at 10:30:05":                                    "[hidden] timeout at 10:30:05",
		"panic at internal/core/queue.go:123":                                      "panic at internal/core/queue.go:123",
		"write me at someone@example.com":                                          "write me at [hidden]",
		`Switch to "queue" from "My Secret Song"`:                                  `Switch to "queue" from [hidden]`,
		i18n.Note("the_storage_cant_be_read_nothing", "error", "connection reset"): "",
	} {
		got := c.text(in)
		if want != "" && got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
	// A title made of words that are ours: the text it is in tells where it begins and ends.
	said := i18n.Error("en", i18n.Err("liquidsoap_stopped_on_its_own_after", "duration", "3s", "error", "signal: killed"))
	if got := c.text(said); !strings.Contains(got, "3s") || !strings.Contains(got, "signal: killed") {
		t.Errorf("%q becomes %q", said, got)
	}
	title := i18n.Show("en", i18n.Note("we_have_been_live_since_hh", "title", "The Music Never Stopped"))
	if strings.Contains(title, "Never") {
		if got := c.text(title); strings.Contains(got, "Never") {
			t.Errorf("%q becomes %q", title, got)
		}
	}
	at, level, text := c.line(`time=2026-12-31T09:42:00.123+01:00 level=ERROR msg="request failed" path=/api/x title="Let It Be" station=3 seconds=12 err="dial tcp: timeout"`)
	if at != "2026-12-31 08:42:00" || level != "ERROR" || text != "request failed · path: [hidden] · title: [hidden] · station: 3 · seconds: 12 · err: dial tcp: timeout" {
		t.Errorf("%q %q %q", at, level, text)
	}
	if l := c.log(strings.Repeat("time=2026-12-31T09:42:00Z level=WARN msg=db err=timeout\n", 5)+"nonsense\n", func(l string) bool { return l == "WARN" }); !strings.Contains(l[1], "(5 times") {
		t.Errorf("%q", l)
	}
}

// Every table gets a row with something recognizable in every text it has, and none of it comes out. The values are words of ours
// too, so a name is not saved by being strange.
func TestHelpFile(t *testing.T) {
	a, e := trial(t)
	var cols []struct{ T, C, K string }
	a.DB.Raw(`SELECT table_name AS t, column_name AS c, data_type AS k FROM information_schema.columns WHERE table_schema = 'public' AND data_type IN ('text', 'character varying', 'jsonb') ORDER BY 1, 2`).Scan(&cols)
	n, secrets := 0, []string{}
	secret := func() string { n++; s := fmt.Sprintf("Qwzx%dSecret", n); secrets = append(secrets, s); return s }
	st := e.Station()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st.Name, st.Description, st.Broadcast.LiveMessage, st.Broadcast.CustomTop, st.Broadcast.StereoToolKey = "Silence Connection", secret(), secret(), secret(), secret()
	st.Access.BannedIPs = []string{"203.0.113.77"}
	must(a.DB.Save(&st).Error)
	must(a.DB.Create(&model.User{Email: "qwzxmail@example.com", Name: "Server Database", PasswordHash: secret()}).Error)
	must(a.DB.Create(&model.Streamer{StationID: st.ID, Username: secret(), DisplayName: "Storage Timeout", Comments: secret()}).Error)
	must(a.DB.Create(&model.Webhook{StationID: st.ID, Name: secret(), Type: "generic", Config: map[string]string{"url": "https://example.com/" + secret(), "secret": secret()}, LastError: secret()}).Error)
	must(a.DB.Create(&model.SmartHome{StationID: st.ID, Address: "qwzxhome.example.com", User: secret(), Password: secret(), Topic: "openregia/" + secret()}).Error)
	must(a.DB.Create(&model.StorageLocation{Type: model.StoreMedia, Name: secret(), Adapter: "s3", S3Bucket: secret(), S3Endpoint: "qwzxbucket.example.com", S3AccessKey: secret(), S3SecretKey: secret()}).Error)
	must(a.DB.Create(&model.LiveVideo{StationID: st.ID, Name: secret(), Platform: "custom", Quality: "720"}).Error)
	must(a.UpdateSettings(func(s *Settings) error {
		s.InstanceName, s.BaseURL, s.HTTPSDomain = secret(), "https://qwzxdomain.example.com", "qwzxdomain.example.com"
		s.SMTPHost, s.SMTPUser, s.SMTPPassword, s.SMTPFrom, s.TurnURL, s.TurnPassword, s.CustomCSS = secret(), secret(), secret(), "qwzxfrom@example.com", secret(), secret(), secret()
		return nil
	}))
	for _, x := range cols { // whatever the others have
		if x.K == "jsonb" {
			continue
		}
		a.DB.Exec("UPDATE "+quoteName(x.T)+" SET "+quoteName(x.C)+" = ? WHERE "+quoteName(x.C)+" = '' AND '"+x.T+"' NOT IN ('stations', 'setting_rows', 'storage_locations', 'roles')", secret())
	}
	e.Reload()
	// And in the logs, as the program writes them.
	title := "The Station Is Ready Again" // all words of ours
	log := ""
	for i, err := range []error{
		&fs.PathError{Op: "open", Path: "/var/openregia/media/silence/" + title + ".mp3", Err: os.ErrNotExist},
		errors.New(`Post "https://discord.example.com/api/webhooks/123456789/` + secret() + `": EOF`),
		i18n.Err("sending_failed_error", "error", secret()),
		errors.New("535 5.7.8 Error: authentication failed for " + secret()),
		errors.New("listener 203.0.113.99 of 2001:db8:77::5 left"),
		errors.New("Storage Timeout cannot sign in, says Server Database of Silence Connection"),
	} {
		log += fmt.Sprintf("time=2026-12-31T09:42:0%d.123+01:00 level=ERROR msg=\"request failed\" station=%d name=%q title=%q user=%q err=%q\n", i, st.ID, secret(), title, "qwzxmail@example.com", i18n.Error("en", err))
	}
	must(os.WriteFile(a.Path("openregia.log"), []byte(log), 0o600))
	must(os.MkdirAll(e.dir(), 0o755))
	must(os.WriteFile(e.LogPath(), []byte("2026/12/31 09:42:00 [queue:2] Prepared \"/var/openregia/media/"+title+".mp3\" (RID 4).\n2026/12/31 09:42:01 [harbor:2] Client 203.0.113.99 "+secret()+" connected.\n2026/12/31 09:42:02 [lang:2] Now playing: "+secret()+"\n"), 0o600))
	began := time.Now()
	f := a.HelpFile(context.Background())
	t.Logf("%d bytes in %v, %d secrets", len(f), time.Since(began), len(secrets))
	low := strings.ToLower(f)
	for _, s := range append(secrets, "qwzx", "example.com", "203.0.113", "2001:db8", "Silence Connection", "Server Database", "Storage Timeout", title, "123456789", "/var/") {
		if i := strings.Index(low, strings.ToLower(s)); i >= 0 {
			t.Errorf("%q is in the file: …%s…", s, f[max(0, i-80):min(len(f), i+80)])
		}
	}
	for _, s := range []string{"OpenRegia: " + Version, "PostgreSQL: ", "== Station 1 ==", "file does not exist", "request failed", "authentication failed", "smtp_password: (set)", "broadcast.crossfade_type: normal", "In the logs it is station"} {
		if !strings.Contains(f, s) {
			t.Errorf("%q is not in the file", s)
		}
	}
	if os.Getenv("SHOW") != "" {
		t.Log(f)
	}
}
