package core

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Everything that holds data about people. Somebody can ask to see theirs or to have it deleted: what is not in this list would not be
// found. A new table goes here, one line is enough, or in nobody: TestPeople fails until it is in one of the two.

// Personal says where a table keeps somebody.
type Personal struct {
	Table string
	What  string   // a text: what it is, for who reads it in the panel
	Told  string   // the part of the privacy notice that talks about it. Empty: the notice gets a part made of What
	Find  []string // where a name, an email, a phone number or a nickname can be
	Words []string // what people wrote: a name can be in there too
	Like  string   // one more way to find what was typed: @like
	Mine  string   // how to find who comes with a code or with an address: @ip, @net, @hearts, @room, @going, @push
	Of    string   // which rows are of the station, when they do not say it: @station, @all
	Key   string   // what tells a row from the others, when it has no id
	Show  []string // what else is shown and given away. First the time, the newest come first
	Set   string   // the person goes and the rest stays, for the totals. Empty: the row goes
	Ask   string   // a text: why it is not chosen by itself
	Page  string   // where to delete it by hand: from here it cannot be
	Apart string   // a text: why it is not searched
}

const (
	ofUsers  = "@all" // who works here belongs to no station: only for who manages the users
	byDJ     = "t.streamer_id IN (SELECT id FROM streamers WHERE station_id = @station AND (username ILIKE @like OR display_name ILIKE @like))"
	sameIP   = "CASE WHEN t.ip LIKE '%:%' THEN CAST(t.ip AS inet) <<= CAST(@net6 AS inet) ELSE t.ip = @ip END" // IPv6 changes at home too, but not its first half
	nobodyIs = "md5(random()::text || t.ctid::text)"
)

var people = []Personal{
	// who listens
	{Table: "listeners", What: i18n.Key("people_listening"), Told: "listening", Mine: sameIP, Show: []string{"started_at", "ended_at", "ip", "user_agent", "country", "region", "city"}, Set: "ip = '', hash = " + nobodyIs + ", user_agent = '', region = '', city = '', lat = 0, lon = 0"},
	{Table: "listener_days", What: i18n.Key("people_listening"), Told: "listening", Apart: i18n.Key("people_apart_days")},
	{Table: "song_requests", What: i18n.Key("people_requests"), Told: "requests", Find: []string{"name"}, Words: []string{"message"}, Mine: "t.ip_hash = @net", Show: []string{"created_at", "(SELECT concat_ws(' - ', m.artist, m.title) FROM media m WHERE m.id = t.media_id) AS track"}, Set: "name = '', message = '', ip_hash = ''"},
	{Table: "song_votes", What: i18n.Key("people_votes"), Told: "votes", Mine: "t.ip_hash = @net", Show: []string{"created_at", "artist", "title", "value"}, Set: "ip_hash = " + nobodyIs},
	{Table: "audition_votes", What: i18n.Key("people_test_votes"), Told: "votes", Mine: "t.ip_hash = @net", Of: "t.audition_id IN (SELECT id FROM auditions WHERE station_id = @station)", Key: "t.audition_id || '-' || t.ip_hash", Show: []string{"created_at", "likes"}, Set: "ip_hash = " + nobodyIs},
	{Table: "studio_messages", What: i18n.Key("people_messages"), Told: "messages", Find: []string{"name"}, Words: []string{"text"}, Mine: "t.ip_hash = @net", Show: []string{"created_at", "length"}},
	{Table: "hearts", What: i18n.Key("people_hearts"), Told: "hearts", Mine: "t.list_id IN (SELECT id FROM heart_lists WHERE key_hash = @hearts)", Key: "t.list_id || '-' || t.song_id", Show: []string{"created_at", "artist", "title"}},
	{Table: "heart_lists", What: i18n.Key("people_hearts"), Told: "hearts", Mine: "t.key_hash = @hearts", Show: []string{"created_at", "opened_at"}},
	{Table: "push_subs", What: i18n.Key("people_alerts"), Told: "alerts", Mine: "t.endpoint = @push", Show: []string{"created_at", "endpoint", "locale"}},
	{Table: "alarms", What: i18n.Key("people_alarms"), Told: "alerts", Mine: "t.endpoint = @push", Show: []string{"created_at", "clock", "days", "timezone"}},
	{Table: "room_messages", What: i18n.Key("people_room_messages"), Told: "room", Find: []string{"nick"}, Words: []string{"text"}, Mine: "t.person_id IN (SELECT id FROM room_people WHERE key_hash = @room OR net = @net)", Show: []string{"created_at"}},
	{Table: "room_people", What: i18n.Key("people_room"), Told: "room", Find: []string{"nick"}, Mine: "t.key_hash = @room OR t.net = @net", Show: []string{"seen_at", "muted_until", "banned_until"}},
	{Table: "quiz_answers", What: i18n.Key("people_quizzes"), Told: "quizzes", Find: []string{"name", "contact"}, Words: []string{"text"}, Mine: "t.who = 'page ' || CAST(@net AS text)", Of: "t.quiz_id IN (SELECT id FROM quizzes WHERE station_id = @station)", Show: []string{"created_at", "place"}, Set: "who = " + nobodyIs + ", name = '', contact = '', text = ''"},
	{Table: "event_goings", What: i18n.Key("people_events"), Told: "events", Mine: "t.key_hash IN @going", Of: "t.event_id IN (SELECT id FROM events WHERE station_id = @station)", Key: "t.event_id || '-' || t.key_hash", Show: []string{"created_at", "(SELECT title FROM events e WHERE e.id = t.event_id) AS event"}},
	{Table: "submissions", What: i18n.Key("people_artists"), Told: "artists", Find: []string{"artist", "owner", "email"}, Words: []string{"title", "note", "answer"}, Mine: "t.ip_hash = @net", Show: []string{"created_at", "state", "terms"}},
	{Table: "gifts", What: i18n.Key("people_gifts"), Told: "gifts", Find: []string{"name"}, Words: []string{"text"}, Show: []string{"created_at", "service", "round(amount / 100.0, 2) AS amount", "currency"}, Set: "name = '', text = ''"},
	{Table: "person_codes", What: i18n.Key("people_codes"), Told: "rights", Apart: i18n.Key("people_apart_sealed")},
	{Table: "stations", What: i18n.Key("people_blocked"), Told: "listening", Of: "t.id = @station", Mine: "jsonb_exists(t.access->'banned_ips', @ip)", Show: []string{"id", "name"}, Page: "settings"},
	{Table: "phone_lines", What: i18n.Key("people_blocked_numbers"), Told: "phone", Find: []string{"blocked"}, Show: []string{"id", "number"}, Page: "djs"},

	// who takes part in the shows
	{Table: "guest_consents", What: i18n.Key("people_guests"), Told: "guests", Find: []string{"name"}, Show: []string{"created_at", "answered_at", "way", "lang", "text", "agreed", "withdrawn"}, Ask: i18n.Key("people_ask_proof")},
	{Table: "posters", What: i18n.Key("people_posters"), Told: "guests", Find: []string{"title", "line"}, Show: []string{"created_at", "title", "line"}},
	{Table: "posts", What: i18n.Key("people_posts"), Told: "team", Find: []string{"by", "approved_by"}, Show: []string{"created_at", "title"}, Set: "by = '', approved_by = ''"},
	{Table: "post_parts", What: i18n.Key("people_posts"), Told: "guests", Words: []string{"title", "text"}, Of: "t.post_id IN (SELECT id FROM posts WHERE station_id = @station)", Show: []string{"sent_at", "name", "title"}},
	{Table: "match_steps", What: i18n.Key("people_players"), Told: "", Find: []string{"who", "by"}, Show: []string{"at", "kind"}, Set: "who = '', by = ''", Ask: i18n.Key("people_ask_public")},
	{Table: "live_sessions", What: i18n.Key("people_recordings"), Told: "guests", Find: []string{"host"}, Like: byDJ, Show: []string{"started_at", "ended_at", "client"}, Page: "djs"},
	{Table: "air_parts", What: i18n.Key("people_air"), Told: "airlog", Apart: i18n.Key("people_apart_voices")},
	{Table: "clips", What: i18n.Key("people_clips"), Told: "guests", Apart: i18n.Key("people_apart_voices")},
	{Table: "prepared_shows", What: i18n.Key("people_prepared"), Told: "guests", Find: []string{"by"}, Show: []string{"created_at", "title"}, Page: "prepared"},
	{Table: "memory_people", What: i18n.Key("people_memory"), Told: "guests", Find: []string{"name", "others"}, Words: []string{"notes", "bio"}, Show: []string{"created_at", "link"}},
	{Table: "tapes", What: i18n.Key("people_tapes"), Told: "guests", Find: []string{"by_name"}, Words: []string{"name", "title"}, Show: []string{"created_at", "day"}, Set: "name = '', title = '', by_name = ''", Ask: i18n.Key("people_ask_tape")},
	{Table: "archive_pieces", What: i18n.Key("people_pieces"), Told: "guests", Words: []string{"title", "story"}, Show: []string{"created_at", "day"}, Set: "title = '', story = ''"},
	{Table: "archive_items", What: i18n.Key("people_archive"), Told: "archive", Find: []string{"people"}, Words: []string{"title", "story", "pictures"}, Show: []string{"created_at", "day", "public"}, Page: "archive"},
	{Table: "archive_asks", What: i18n.Key("people_archive_asks"), Told: "archive", Find: []string{"name", "contact"}, Words: []string{"text"}, Show: []string{"created_at", "title", "done_at"}},
	{Table: "memory_entries", What: i18n.Key("people_memory_shows"), Told: "guests", Words: []string{"title", "subjects", "summary"}, Show: []string{"at"}, Set: "title = '', subjects = '[]', summary = '', by_hand = true"},
	{Table: "reels", What: i18n.Key("people_reels"), Told: "guests", Find: []string{"by"}, Show: []string{"created_at", "title"}, Page: "reels"},
	{Table: "episodes", What: i18n.Key("people_episodes"), Told: "guests", Words: []string{"title", "description"}, Of: "t.podcast_id IN (SELECT id FROM podcasts WHERE station_id = @station)", Show: []string{"created_at"}, Page: "podcasts"},

	// who pays, and who gets what the station sends
	{Table: "campaigns", What: i18n.Key("people_sponsors"), Told: "team", Find: []string{"name"}, Words: []string{"notes"}, Show: []string{"created_at"}, Page: "sponsors"},
	{Table: "sponsor_doors", What: i18n.Key("people_sponsor_mail"), Told: "team", Find: []string{"mail"}, Show: []string{"seen_at"}, Set: "mail = ''"},
	{Table: "supporters", What: i18n.Key("people_supporters"), Told: "supporters", Find: []string{"name", "email"}, Show: []string{"created_at", "until", "seen_at"}},
	{Table: "bulletin_readers", What: i18n.Key("people_letter"), Told: "letter", Find: []string{"email"}, Show: []string{"asked_at", "confirmed_at", "state"}},
	{Table: "quotes", What: i18n.Key("people_quotes"), Told: "team", Find: []string{"customer", "address", "email"}, Words: []string{"notes"}, Show: []string{"created_at", "number", "state"}, Ask: i18n.Key("people_ask_quotes")},
	{Table: "open_numbers", What: i18n.Key("people_who_answers_sponsors"), Told: "team", Find: []string{"contact"}, Show: []string{"id"}, Set: "contact = ''"},
	{Table: "ad_sales", What: i18n.Key("people_who_answers_sponsors"), Told: "team", Find: []string{"mail"}, Show: []string{"id"}, Set: "mail = ''"},
	{Table: "sponsor_asks", What: i18n.Key("people_sponsor_asks"), Told: "team", Find: []string{"answered_by"}, Words: []string{"note", "answer"}, Show: []string{"created_at", "name", "state"}, Set: "note = '', answer = '', answered_by = ''"},
	{Table: "month_sponsors", What: i18n.Key("people_sponsor_mail"), Told: "team", Find: []string{"mail"}, Show: []string{"id"}, Set: "mail = ''"},
	{Table: "month_posts", What: i18n.Key("people_month"), Told: "team", Find: []string{"mails"}, Show: []string{"id"}, Set: "mails = (SELECT coalesce(jsonb_agg(x), '[]') FROM jsonb_array_elements_text(t.mails) x WHERE x NOT ILIKE @like)"},
	{Table: "month_sents", What: i18n.Key("people_month_sent"), Told: "team", Find: []string{"dest"}, Show: []string{"sent_at", "month"}, Set: "dest = " + nobodyIs},

	// who works here
	{Table: "streamers", What: i18n.Key("people_djs"), Told: "team", Find: []string{"username", "display_name"}, Words: []string{"comments"}, Show: []string{"id"}, Page: "djs"},
	{Table: "dj_chats", What: i18n.Key("people_telegram"), Told: "team", Like: byDJ, Show: []string{"created_at", "chat_id"}},
	{Table: "shifts", What: i18n.Key("people_shifts"), Told: "team", Words: []string{"note"}, Like: byDJ, Show: []string{"start", "until"}, Page: "djs"},
	{Table: "board_items", What: i18n.Key("people_board"), Told: "team", Find: []string{"by_name", "done_by"}, Words: []string{"text"}, Show: []string{"created_at"}, Ask: i18n.Key("people_ask_team")},
	{Table: "shift_logs", What: i18n.Key("people_shift_logs"), Told: "team", Find: []string{"host", "noted_by"}, Words: []string{"notes"}, Like: byDJ, Show: []string{"started_at", "ended_at"}, Set: "host = '', noted_by = '', notes = ''"},
	{Table: "news_items", What: i18n.Key("people_news"), Told: "team", Find: []string{"by_name"}, Words: []string{"text"}, Show: []string{"created_at"}, Set: "by_name = ''", Page: "newsroom"},
	{Table: "newscasts", What: i18n.Key("people_news"), Told: "team", Apart: i18n.Key("people_apart_voices")},
	{Table: "practices", What: i18n.Key("people_practice"), Told: "team", Find: []string{"name", "note_by"}, Words: []string{"note"}, Show: []string{"created_at", "length"}},
	{Table: "podcasts", What: i18n.Key("people_podcasts"), Told: "team", Find: []string{"author", "email"}, Show: []string{"created_at", "title"}, Page: "podcasts"},
	{Table: "shows", What: i18n.Key("people_shows"), Told: "team", Find: []string{"hosts"}, Show: []string{"created_at", "name"}, Page: "shows"},
	{Table: "eyes", What: i18n.Key("people_eyes"), Told: "team", Find: []string{"emails"}, Show: []string{"created_at", "name"}, Set: "emails = (SELECT coalesce(jsonb_agg(x), '[]') FROM jsonb_array_elements_text(t.emails) x WHERE x NOT ILIKE @like)"},
	{Table: "sftp_users", What: i18n.Key("people_sftp"), Told: "team", Find: []string{"username"}, Show: []string{"id"}, Page: "integrations"},
	{Table: "two_asks", What: i18n.Key("people_two_yeses"), Told: "team", Find: []string{"user_name", "second_name"}, Show: []string{"created_at", "what", "result", "done_at"}, Page: "logs"},
	{Table: "audit_logs", What: i18n.Key("people_log"), Told: "team", Find: []string{"user_name", "target"}, Show: []string{"created_at", "operation", "class"}, Page: "logs"},
	{Table: "users", What: i18n.Key("people_users"), Told: "team", Find: []string{"email", "name"}, Of: ofUsers, Show: []string{"created_at"}, Page: "/system/users"},
	{Table: "telegram_chats", What: i18n.Key("people_telegram"), Told: "team", Find: []string{"name"}, Of: ofUsers, Show: []string{"created_at", "chat_id"}},
	{Table: "devices", What: i18n.Key("people_devices"), Told: "team", Find: []string{"name"}, Like: "t.user_id IN (SELECT id FROM users WHERE email ILIKE @like OR name ILIKE @like)", Of: ofUsers, Show: []string{"created_at", "name", "rang_at"}},
	{Table: "device_choices", What: i18n.Key("people_devices"), Told: "team", Apart: i18n.Key("people_apart_account")},
	{Table: "sessions", What: i18n.Key("people_sessions"), Told: "team", Mine: sameIP, Like: "t.user_id IN (SELECT id FROM users WHERE email ILIKE @like OR name ILIKE @like)", Of: ofUsers, Show: []string{"created_at", "last_seen", "ip", "user_agent"}},
	{Table: "api_keys", What: i18n.Key("people_users"), Told: "team", Apart: i18n.Key("people_apart_account")},
	{Table: "passkeys", What: i18n.Key("people_users"), Told: "team", Apart: i18n.Key("people_apart_account")},
	{Table: "login_tokens", What: i18n.Key("people_users"), Told: "team", Apart: i18n.Key("people_apart_account")},
	{Table: "user_roles", What: i18n.Key("people_users"), Told: "team", Apart: i18n.Key("people_apart_account")},
	{Table: "bot_accounts", What: i18n.Key("people_bots"), Told: "team", Apart: i18n.Key("people_apart_account")},
	{Table: "openregia_undo", What: i18n.Key("people_undo"), Told: "backups", Apart: i18n.Key("people_apart_undo")},
}

// nobody are the tables without data about people: music, schedule, settings, and numbers that are only totals.
var nobody = []string{"analytics", "announcements", "auditions", "automations", "beds", "bot_calls", "bulletin_issues", "bulletin_plans", "chart_weeks", "clocks", "computers", "custom_fields", "deck_keys", "episode_plays",
	"events", "experiments", "feeds", "fetches", "gift_doors", "given_shows", "goals", "hls_streams", "instead_plays", "jingles", "languages", "live_videos", "matches", "media", "media_details", "media_energies", "media_pairs",
	"media_points", "media_singings", "media_sounds", "media_xrays", "memory_visits", "month_pages", "mounts", "music_sources", "news_desks", "pads", "passages", "plan_runs", "past_credits", "past_marks", "past_mornings", "playlist_folders",
	"playlist_media", "playlists", "queue_items", "quizzes", "relays", "role_permissions", "roles", "rotation_dates", "rundowns", "schedule_items", "seasons", "serials", "setting_rows", "shop_places", "shop_says", "smart_homes", "social_accounts", "song_histories", "status_stops", "status_works",
	"storage_locations", "support_plans", "taken_shows", "templates", "track_lyrics", "two_rules", "unprocessable_media", "venue_nights", "viewer_samples", "vitals", "webhooks", "year_pages"}

// ---------------------------------------------------------------- who is looked for

// Person is who asks for their data: by what they wrote of themselves, or by where they write from and what their browser keeps.
type Person struct {
	Typed  string   `json:"-"`
	IP     string   `json:"ip"`
	Hearts string   `json:"hearts"` // these are the hashes the tables have, never the codes
	Room   string   `json:"room"`
	Push   string   `json:"push"`
	Going  []string `json:"going"`
}

const personCodeDays = 30

// PersonCode gives a short code for who asks from their browser.
func (a *App) PersonCode(station uint, p Person) (string, time.Time, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", time.Time{}, err
	}
	raw := make([]byte, 10)
	_, _ = rand.Read(raw)
	code := base32.StdEncoding.EncodeToString(raw) // letters and digits that nobody takes for others, also on the phone
	code = code[:4] + "-" + code[4:8] + "-" + code[8:12]
	x := &model.PersonCode{StationID: station, Hash: HashToken(code), Data: string(b), ExpiresAt: time.Now().AddDate(0, 0, personCodeDays)}
	return code, x.ExpiresAt, a.DB.Create(x).Error
}

// Person reads what was typed: a code, an address of a connection, or the name, the email, the number or the nickname of somebody.
func (a *App) Person(station uint, typed string) (*Person, error) {
	typed = strings.TrimSpace(typed)
	var x model.PersonCode
	if len(typed) == 14 && a.DB.Where("station_id = ? AND hash = ? AND expires_at > now()", station, HashToken(strings.ToUpper(typed))).Limit(1).Find(&x).RowsAffected > 0 {
		var p Person
		return &p, json.Unmarshal([]byte(x.Data), &p)
	}
	if ip, err := netip.ParseAddr(typed); err == nil {
		return &Person{IP: ip.Unmap().WithZone("").String()}, nil
	}
	if utf8.RuneCountInString(typed) < 2 {
		return nil, i18n.Err("write_at_least_two_letters")
	}
	return &Person{Typed: typed}, nil
}

// args are the values of the conditions. A list is never empty: IN () is not SQL.
func (p *Person) args(a *App, station uint, all bool) map[string]any {
	m := map[string]any{"station": station, "all": all, "ip": nil, "net": nil, "net6": nil, "hearts": nil, "room": nil, "push": nil, "going": []string{""}, "like": nil, "typed": strings.ToLower(p.Typed), "digits": nil}
	for k, v := range map[string]string{"ip": p.IP, "hearts": p.Hearts, "room": p.Room, "push": p.Push} {
		if v != "" {
			m[k] = v
		}
	}
	if p.IP != "" {
		net := NetOf(p.IP)
		m["net"] = HashToken(net + a.Settings().Secret)[:32]
		if strings.Contains(net, ":") {
			m["net6"] = net
		}
	}
	if len(p.Going) > 0 {
		m["going"] = p.Going
	}
	if p.Typed != "" {
		m["like"] = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(p.Typed) + "%"
		if utf8.RuneCountInString(p.Typed) < 3 { // so short, it would be inside of everything
			m["like"] = strings.Trim(m["like"].(string), "%")
		}
		if d := p.number(); d != "" {
			m["digits"] = "%" + d + "%"
		}
	}
	return m
}

// number is a phone number without what people write in between, and without the prefix of the country that is not always there.
func (p *Person) number() string {
	d := strings.NewReplacer("+", "", "(", "", ")", "", "-", "", ".", "", "/", "", " ", "").Replace(p.Typed)
	if len(d) < 6 || strings.Trim(d, "0123456789") != "" {
		return ""
	}
	return d[max(0, len(d)-9):]
}

// where is the condition that finds a person in a table, which is called t. said is the one of the rows that only talk about them: the
// words are of somebody else, or of who did not write their name.
func (x *Personal) where(p *Person) (all, said string) {
	typed := func(cols []string) (l []string) {
		for _, c := range cols {
			c = "t." + quoteName(c) + "::text"
			l = append(l, c+" ILIKE @like")
			if p.number() != "" {
				l = append(l, `regexp_replace(`+c+`, '[^0-9]', '', 'g') LIKE @digits`)
			}
		}
		return l
	}
	own, l := []string{x.Mine}, []string{}
	if p.Typed != "" {
		own, l = append(typed(x.Find), x.Like), typed(x.Words)
	}
	own = slices.DeleteFunc(own, func(s string) bool { return s == "" })
	if l = append(l, own...); len(l) == 0 || x.Apart != "" {
		return "", ""
	}
	if said = "true"; len(own) > 0 {
		said = "(" + strings.Join(own, " OR ") + ") IS NOT TRUE"
	}
	of := x.Of
	if of == "" {
		of = "t.station_id = @station"
	}
	return "(" + of + ") AND (" + strings.Join(l, " OR ") + ")", said
}

func (x *Personal) key() string {
	if x.Key != "" {
		return x.Key
	}
	return "t.id"
}

// ---------------------------------------------------------------- what there is

// Found is what a table has of somebody.
type Found struct {
	Table string      `json:"table"`
	What  string      `json:"what"`
	Stays bool        `json:"stays"` // deleted, the row stays without the person
	Ask   string      `json:"ask"`
	Page  string      `json:"page"`
	Count int64       `json:"count"`
	Cols  [][2]string `json:"cols"` // the names of the columns, and what they are for who reads
	Rows  []FoundRow  `json:"rows"`
}

type FoundRow struct {
	Key  string          `json:"key"`
	N    int64           `json:"-"`
	Said bool            `json:"said"` // it only talks about them
	Row  json.RawMessage `json:"row"`
}

// FindPerson looks in every table. all: also among who works on the server.
func (a *App) FindPerson(station uint, p *Person, all bool, most int) ([]Found, error) {
	out := []Found{}
	args := p.args(a, station, all)
	for i := range people {
		x := &people[i]
		where, said := x.where(p)
		if where == "" {
			continue
		}
		cols, names := []string{}, [][2]string{}
		for _, c := range slices.Concat(x.Show[:1], x.Find, x.Words, x.Show[1:]) {
			name := c[strings.LastIndex(c, " ")+1:]
			if name != "id" {
				names = append(names, [2]string{name, personCols[name]})
			}
			if !strings.Contains(c, " ") {
				c = "t." + quoteName(c)
			}
			cols = append(cols, c)
		}
		var rows []FoundRow
		err := a.DB.Raw(fmt.Sprintf(`SELECT (%s)::text AS key, count(*) OVER () AS n, %s AS said, (SELECT row_to_json(r) FROM (SELECT %s) r) AS row FROM %s t WHERE %s ORDER BY t.%s DESC NULLS LAST LIMIT %d`,
			x.key(), said, strings.Join(cols, ", "), quoteName(x.Table), where, quoteName(x.Show[0]), most), args).Scan(&rows).Error
		if err != nil {
			return nil, fmt.Errorf("%s: %w", x.Table, err)
		}
		if len(rows) > 0 {
			out = append(out, Found{Table: x.Table, What: x.What, Stays: x.Set != "", Ask: x.Ask, Page: x.Page, Count: rows[0].N, Cols: names, Rows: rows})
		}
	}
	return out, nil
}

// personCols are the texts for the columns. Who reads sees the name of the column when there is none here.
var personCols = map[string]string{"created_at": i18n.Key("when"), "started_at": i18n.Key("when"), "seen_at": i18n.Key("when"), "sent_at": i18n.Key("when"), "at": i18n.Key("when"), "start": i18n.Key("when"),
	"ended_at": i18n.Key("people_until"), "until": i18n.Key("people_until"), "name": i18n.Key("name"), "display_name": i18n.Key("name"), "nick": i18n.Key("people_nick"), "host": i18n.Key("name"), "hosts": i18n.Key("name"),
	"who": i18n.Key("name"), "by": i18n.Key("name"), "author": i18n.Key("name"), "text": i18n.Key("text"), "message": i18n.Key("text"), "note": i18n.Key("notes"), "notes": i18n.Key("notes"), "comments": i18n.Key("notes"),
	"email": i18n.Key("email"), "emails": i18n.Key("email"), "mail": i18n.Key("email"), "mails": i18n.Key("email"), "dest": i18n.Key("email"), "ip": i18n.Key("ip"), "user_agent": i18n.Key("people_browser"),
	"country": i18n.Key("country"), "region": i18n.Key("region"), "city": i18n.Key("city"), "track": i18n.Key("track"), "artist": i18n.Key("artist"), "title": i18n.Key("title"), "value": i18n.Key("people_vote"),
	"likes": i18n.Key("people_vote"), "amount": i18n.Key("amount"), "contact": i18n.Key("people_contact"), "blocked": i18n.Key("people_blocked_numbers"), "answered_by": i18n.Key("name"), "user_name": i18n.Key("name"),
	"by_name": i18n.Key("name"), "done_by": i18n.Key("people_done_by"), "note_by": i18n.Key("people_note_by"), "username": i18n.Key("username"), "length": i18n.Key("people_seconds"), "opened_at": i18n.Key("people_last_time"), "last_seen": i18n.Key("people_last_time"), "locale": i18n.Key("language"), "lang": i18n.Key("language"), "clock": i18n.Key("time"), "days": i18n.Key("days"), "timezone": i18n.Key("time_zone"),
	"muted_until": i18n.Key("people_muted"), "banned_until": i18n.Key("people_banned"), "place": i18n.Key("people_from"), "event": i18n.Key("event"), "service": i18n.Key("people_service"), "currency": i18n.Key("currency"), "number": i18n.Key("people_line"), "answered_at": i18n.Key("answered_at"), "way": i18n.Key("people_way"), "agreed": i18n.Key("people_agreed"), "withdrawn": i18n.Key("people_withdrawn"),
	"kind": i18n.Key("kind"), "client": i18n.Key("program"), "description": i18n.Key("description"), "answer": i18n.Key("people_reply"), "state": i18n.Key("people_state"), "month": i18n.Key("month"), "endpoint": i18n.Key("people_push"), "chat_id": i18n.Key("people_chat"), "target": i18n.Key("people_about"), "operation": i18n.Key("people_operation"), "class": i18n.Key("kind")}

// ForgetPerson deletes what was chosen: of each table the rows with these keys, or all those that were found when there are none. It must
// be called without a change (see undo.go): what is deleted here cannot be put back, and the older copies go too.
func (a *App) ForgetPerson(station uint, p *Person, all bool, pick map[string][]string) (map[string]int64, error) {
	gone := map[string]int64{}
	args := p.args(a, station, all)
	e := a.Engine(station)
	for i := range people {
		x := &people[i]
		where, _ := x.where(p)
		if where == "" || x.Page != "" {
			continue
		}
		keys, picked := pick[x.Table]
		if picked {
			w := where
			if args["keys"] = keys; len(keys) > 0 {
				w += " AND (" + x.key() + ")::text IN @keys"
			}
			n, err := a.forgetRows(e, x, w, args)
			if err != nil {
				return gone, fmt.Errorf("%s: %w", x.Table, err)
			}
			gone[x.Table] = n
		}
		if _, kept := undoTables[x.Table]; kept && (picked || x.Ask == "") { // what was changed or deleted before is kept there for some days
			if err := a.DB.Exec(fmt.Sprintf(`DELETE FROM openregia_undo u WHERE u.tbl = '%s' AND EXISTS (SELECT 1 FROM (VALUES (u.old), (u.new)) v (j), jsonb_populate_record(NULL::%s, v.j) t WHERE v.j IS NOT NULL AND %s)`, x.Table, quoteName(x.Table), where), args).Error; err != nil {
				return gone, fmt.Errorf("%s: %w", x.Table, err)
			}
		}
	}
	return gone, nil
}

// forgetRows takes the rows of a table away. Some have files, or are on the screens of who is looking.
func (a *App) forgetRows(e *Engine, x *Personal, where string, args map[string]any) (int64, error) {
	t := quoteName(x.Table)
	rows := func(dst any) *gorm.DB { return a.DB.Raw("SELECT t.* FROM "+t+" t WHERE "+where, args).Scan(dst) }
	switch x.Table {
	case "studio_messages":
		var l []model.StudioMessage
		q := rows(&l)
		for i := range l {
			a.DropMessage(&l[i])
		}
		return int64(len(l)), q.Error
	case "submissions":
		return a.DropSubmissions("id IN (SELECT t.id FROM submissions t WHERE "+where+")", args)
	case "practices":
		var l []model.Practice
		q := rows(&l)
		for i := range l {
			a.DropPractice(&l[i])
		}
		return int64(len(l)), q.Error
	case "memory_people":
		var l []model.MemoryPerson
		q := rows(&l)
		for i := range l {
			_ = os.Remove(a.PersonArt(l[i].ID))
			if err := a.forgetFace(a.DB, &l[i]); err != nil {
				return int64(i), err
			}
		}
		return int64(len(l)), q.Error
	case "posters":
		var l []model.Poster
		q := rows(&l)
		for i := range l {
			_ = os.Remove(a.PosterArt(l[i].ID)) // for good: not to the bin
			a.DB.Delete(&l[i])
		}
		return int64(len(l)), q.Error
	case "room_people":
		var l []model.RoomPerson
		q := rows(&l)
		for i := range l {
			if err := e.forgetPerson(&l[i]); err != nil {
				return int64(i), err
			}
		}
		return int64(len(l)), q.Error
	case "room_messages":
		var l []model.RoomMessage
		q := a.DB.Raw("DELETE FROM "+t+" t WHERE "+where+" RETURNING t.*", args).Scan(&l)
		return int64(len(l)), e.dropRoom(q.Error, l)
	}
	sql := "DELETE FROM " + t + " t WHERE " + where
	if x.Set != "" {
		sql = "UPDATE " + t + " t SET " + x.Set + " WHERE " + where
	}
	if x.Table == "listeners" {
		return a.forgetListens(sql, where, args)
	}
	q := a.DB.Exec(sql, args)
	return q.RowsAffected, q.Error
}

// PersonFile tells where the voice of somebody is, for the tables that have one. The key is the one of a row that was found.
func (a *App) PersonFile(table string) func(key string) string {
	path := map[string]func(uint) string{"studio_messages": a.MessagePath, "practices": a.PracticePath}[table]
	if path == nil {
		return nil
	}
	return func(key string) string {
		id, _ := strconv.ParseUint(key, 10, 64)
		p := path(uint(id))
		if _, err := os.Stat(p); err != nil {
			return ""
		}
		return p
	}
}

// PeopleApart is what a search cannot find, and why.
func (a *App) PeopleApart() [][2]string {
	out := [][2]string{}
	for i := range people {
		if x := [2]string{people[i].What, people[i].Apart}; x[1] != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
