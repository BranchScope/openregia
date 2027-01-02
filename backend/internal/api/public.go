package api

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

func (s *Server) publicRoutes() {
	const base = "/api/public/{station}"
	// open: always available. The others need the public page to be on.
	pub := func(method, sub, summary string, open bool, fn Handler) {
		s.handle(method, base+sub, "public", summary, func(c *Ctx) error {
			if !open && !c.Station.EnablePublicPage && (c.User == nil || !core.CanStation(c.User, c.Station.ID, "view")) {
				return errNotFound
			}
			c.W.Header().Set("Access-Control-Allow-Origin", "*")
			return fn(c)
		})
	}
	s.mux.HandleFunc("OPTIONS /api/public/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-OpenRegia, X-Language")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
	})

	s.handle("GET", "/api/public/stations", "public", "all_stations_with_whats_on_air", publicStations)
	pub("GET", "", "station_page", false, publicStation)
	pub("GET", "/recommended", "other_stations_suggested_on_the_page", false, recommendedStations)
	pub("GET", "/nowplaying", "whats_on_air", true, nowPlaying)
	pub("GET", "/nowplaying.txt", "title_on_air_as_plain_text", true, nowPlayingText)
	pub("GET", "/events", "whats_on_air_in_real_time", true, s.publicEvents)
	pub("GET", "/stage", "what_devices_need_to_draw_the_video", false, s.stage)
	pub("GET", "/look", "how_the_live_video_looks", false, videoLook)
	pub("GET", "/camera", "the_camera_of_the_host", false, s.reel)
	pub("GET", "/heard", "the_moment_a_player_started_from", false, heard)
	pub("POST", "/together", "a_device_that_listens_together", false, s.together)
	pub("GET", "/together/clock", "the_clock_of_the_server", false, s.serverClock)
	pub("GET", "/together/link", "the_link_to_listen_together", false, s.togetherLink)

	// ------------------------------------------------ images
	pub("GET", "/art/{id}", "cover_of_a_track", true, songArt)
	pub("GET", "/logo/{size}", "the_logo_in_the_size_a_directory_asks", true, publicLogo)
	pub("GET", "/branding/{kind}", "logo_background_or_default_cover", true, brandingImage)
	pub("GET", "/picture/{id}", "picture_of_a_theme", true, themePicture)
	pub("GET", "/streamer-art/{id}", "dj_photo", true, streamerArt)
	pub("GET", "/manifest.webmanifest", "manifest_to_install_the_page", true, manifest)

	// ------------------------------------------------ schedule, requests, votes, messages
	pub("GET", "/schedule", "schedule_for_the_week", false, publicSchedule)
	s.publicShows(pub)

	pub("GET", "/year/{year}", "the_year_of_a_station", false, publicYear)
	pub("GET", "/requests", "tracks_that_can_be_requested", false, requestable)
	pub("POST", "/requests", "request_a_track", false, s.requestSong)
	pub("GET", "/past", "tracks_you_can_go_back_to", true, func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).PastSongs()) })
	pub("POST", "/vote", "vote_for_the_track_on_air_value", false, s.voteSong)
	pub("POST", "/messages", "write_to_the_studio", false, s.writeMessage)
	pub("POST", "/voice-message", "record_a_message_for_the_studio", false, s.sendVoice)
	pub("GET", "/next-vote", "the_vote_for_the_next_track", true, func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).NextVote()) })
	pub("POST", "/next-vote", "vote_for_the_next_track", false, s.voteNext)
	s.publicAuditions(pub)
	s.publicHearts(pub)
	s.publicRoom(pub)
	s.publicVenue(pub)
	s.eventPages(pub)
	s.archivePages(pub)

	pub("GET", "/goal", "what_the_station_needs_money_for", true, func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).PublicGoal()) })
	pub("POST", "/gifts/{service}/{key}", "a_service_tells_about_a_gift", true, s.giftArrives)
	pub("POST", "/supporter", "what_a_code_opens", true, s.openSupporter)
	pub("POST", "/supporter/find", "the_code_of_who_has_just_given", true, s.findSupporter)
	pub("GET", "/quiz", "the_quiz_that_is_open", true, publicQuiz)
	pub("POST", "/quiz/{id}", "answer_a_quiz", false, s.answerQuiz)
	pub("POST", "/letter", "ask_for_the_weekly_letter", false, s.askLetter)
	pub("GET", "/letter/{key}", "the_letter_of_a_reader", true, s.reader(readerPage))
	pub("POST", "/letter/{key}", "confirm_the_weekly_letter", true, s.reader(confirmLetter))
	pub("GET", "/letter/{key}/stop", "stop_the_weekly_letter", true, stopPage)
	pub("POST", "/letter/{key}/stop", "stop_the_weekly_letter", true, s.reader(stopLetter))
	pub("GET", "/chart", "the_last_weekly_chart", true, publicChart)
	pub("GET", "/day", "what_went_on_air_in_a_day", false, s.publicDay)
	pub("GET", "/numbers/{key}", "the_numbers_of_a_station_through_their_link", true, s.openNumbers)
	pub("GET", "/month/{key}", "the_page_of_a_month_through_its_link", true, s.openMonth)
	s.publicShops(pub)
	s.publicStatus(pub)
	pub("POST", "/alexa", "what_alexa_asks", true, s.alexa)
	pub("GET", "/alexa/{file}", "the_pictures_alexa_shows", true, alexaPicture)

	// ------------------------------------------------ on demand
	pub("GET", "/ondemand", "tracks_to_listen_to_on_demand", false, onDemand)
	pub("GET", "/ondemand/{id}/audio", "audio_of_an_on_demand_track", false, onDemandAudio)

	// ------------------------------------------------ podcasts

	pub("GET", "/podcasts", "podcast", true, publicPodcasts)
	pub("GET", "/podcasts/{id}", "podcast_with_its_episodes", true, podcastPage)
	pub("GET", "/podcasts/{id}/art.jpg", "podcast_cover", true, podcastCover)
	pub("GET", "/podcasts/{id}/episodes/{episode}/{file}", "audio_or_cover_of_an_episode", true, episodeFile)
	pub("POST", "/podcasts/{id}/episodes/{episode}/heard", "which_seconds_of_an_episode_were_heard", true, heardEpisode)
}

func publicStations(c *Ctx) error {
	c.W.Header().Set("Access-Control-Allow-Origin", "*")
	var sts []model.Station
	c.DB.Where("is_enabled AND enable_public_page").Order(clause.OrderBy{Expression: clause.Expr{SQL: "id = ? DESC, name", Vars: []any{c.App.Settings().MainStationID}}}).Find(&sts) // the main station comes first
	out := []any{}
	for _, st := range sts {
		out = append(out, map[string]any{"nowplaying": c.App.Engine(st.ID).NowPlaying(), "branding": publicBranding(&st)})
	}
	return c.JSON(out)
}

func publicStation(c *Ctx) error { return c.JSON(stationPage(c.App, c.Station)) }

// stationPage is what the page of a station needs to begin.
func stationPage(a *core.App, st *model.Station) map[string]any {
	var od int64
	var n struct{ Shows, Podcasts, Events int64 }
	a.DB.Raw(`SELECT (SELECT count(*) FROM shows WHERE station_id = @id AND is_enabled) AS shows, (SELECT count(*) FROM podcasts WHERE station_id = @id AND is_enabled) AS podcasts,
		(SELECT count(*) FROM events WHERE station_id = @id AND is_enabled AND ends_at > now()) AS events`, sql.Named("id", st.ID)).Scan(&n)
	if st.EnableOnDemand {
		a.DB.Model(&model.Media{}).Select("1").Where("storage_id = ? AND "+core.Replayable, st.MediaStorageID, st.ID).Limit(1).Scan(&od) // one is enough to show the list
	}
	return map[string]any{"standby": a.StandbyAddress(), "addresses": a.Addresses(), "nowplaying": a.Engine(st.ID).NowPlaying(), "branding": publicBranding(st), "theme": publicTheme(a.Engine(st.ID).PageLook(st.Branding)), "together": st.EnableTogether && st.EnableHLS, "votes": st.EnableVotes, "hearts": st.EnableHearts, "room": st.Room.Enabled, "venue": a.Engine(st.ID).VenueFromHome(), "messages": st.EnableMessages, "voice_messages": st.EnableMessages && st.EnableVoiceMessages, "next_vote": st.NextVote.Enabled, "auditions": a.Engine(st.ID).Auditions(), "dedications": st.Dedications, "chart": st.Chart.Enabled, "days": !st.HideDays && st.HistoryItems > 0, "requests": st.EnableRequests,
		"on_demand": od > 0, "on_demand_download": st.EnableOnDemandDownload, "podcasts": n.Podcasts, "shows": n.Shows, "events": n.Events, "archive": a.HasArchive(st), "djs": st.EnableStreamers, "synthetic": a.Engine(st.ID).Synthetic(), "recommends": st.Recommend.Enabled || st.Recommend.MainLink, "gives": gives(a, st), "letter": a.BulletinOn(st.ID), "year": st.YearShown, "artists": st.Submit.On, "status": st.Status.On}
}

func recommendedStations(c *Ctx) error {
	r := c.Station.Recommend
	out := map[string]any{"title": r.Title, "place": cmp.Or(r.Place, "bottom"), "style": cmp.Or(r.Style, "cards"), "show_song": r.ShowSong, "stations": recommended(c), "main": nil}
	if m := c.App.MainStation(); r.MainLink && m != nil && m.ID != c.Station.ID {
		out["main"] = map[string]string{"name": m.Name, "short_name": m.ShortName}
	}
	return c.JSON(out)
}

func nowPlaying(c *Ctx) error {
	return c.JSON(c.App.Engine(c.Station.ID).NowPlaying())
}

func nowPlayingText(c *Ctx) error {
	np := c.App.Engine(c.Station.ID).NowPlaying()
	c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.W.Header().Set("Cache-Control", "no-store")
	if np.Now != nil {
		fmt.Fprint(c.W, np.Now.Text)
	}
	return nil
}

func (s *Server) publicEvents(c *Ctx) error {
	return s.sse(c, c.Station.ID, func(e *core.Event) bool { return e.Public }, func(send func(string, any)) {
		send("nowplaying", c.App.Engine(c.Station.ID).NowPlaying())
		// Also when there are none: a page that comes back after a while may still be showing one that is over.
		send("next-vote", c.App.Engine(c.Station.ID).NextVote())
		send("quiz", core.QuizView(c.App.Engine(c.Station.ID).Quiz()))
		send("goal", c.App.Engine(c.Station.ID).PublicGoal())
		if b := c.App.Engine(c.Station.ID).NextVote(); b != nil {
			send("next-vote", b)
		}
		if q := core.QuizView(c.App.Engine(c.Station.ID).Quiz()); q != nil {
			send("quiz", q)
		}
		if g := c.App.Engine(c.Station.ID).PublicGoal(); g != nil {
			send("goal", g)
		}
		if m := c.App.Engine(c.Station.ID).PublicMatch(); m != nil {
			send("match", m)
		}
	})
}

func videoLook(c *Ctx) error {
	return c.JSON(map[string]any{"look": json.RawMessage(lookOf(c.Station)), "branding": publicBranding(c.Station), "on": c.App.Engine(c.Station.ID).Filming()})
}

func heard(c *Ctx) error {
	at, ok := c.App.Hub.Heard(c.Station.ID, c.Q("tag"))
	if !ok {
		return errNotFound
	}
	return c.JSON(map[string]int64{"at": at.UnixMilli()})
}

func manifest(c *Ctx) error {
	st := c.Station
	c.W.Header().Set("Content-Type", "application/manifest+json")
	icon := "/api/public/" + st.ShortName + "/branding/logo?v=" + st.Branding.Logo
	typ := "image/svg+xml"
	if st.Branding.Logo != "" {
		typ = "image/png"
	}
	name, start := st.Name, "/"+st.ShortName
	if c.Q("dj") != "" { // the studio of its DJs: an app of its own
		name, start = "DJ "+st.Name, start+"/dj"
		return c.JSON(app(name, start, start, icon, typ, st))
	}
	if id, err := strconv.Atoi(c.Q("show")); err == nil && id > 0 { // installed from the page of a show, to get its alerts on iPhone
		start += "/show/" + strconv.Itoa(id)
	}
	return c.JSON(app(name, start, "/"+st.ShortName, icon, typ, st))
}

// app describes a page that can be installed. base is what makes it different from the others, and where it ends.
func app(name, start, base, icon, typ string, st *model.Station) map[string]any {
	return map[string]any{"name": name, "short_name": name, "id": base, "start_url": start, "scope": base, "display": "standalone", "background_color": "#ffffff", "theme_color": cmp.Or(st.Branding.Accent, "#e4572e"),
		"icons": []any{map[string]string{"src": icon, "sizes": "any", "type": typ, "purpose": "any"}}}
}

func publicSchedule(c *Ctx) error {
	now := time.Now().In(c.Loc())
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, c.Loc())
	return c.JSON(named(c, calendar(c, from, from.AddDate(0, 0, 7), false)))
}

// recommended lists the stations to suggest right now: only those with an open page, and only
// at the chosen times, in the time zone of the station that suggests them.
func recommended(c *Ctx) []any {
	out, r := []any{}, c.Station.Recommend
	if !r.Enabled {
		return out
	}
	for _, x := range r.Stations {
		st := c.App.PublicStation(x.StationID)
		if st == nil || st.ID == c.Station.ID || (len(x.Slots) > 0 && !schedule.Active(x.Slots, time.Now().In(c.Loc()))) {
			continue
		}
		np := c.App.Engine(st.ID).NowPlaying()
		if (x.When == "on_air" && !np.Online) || (x.When == "live" && !np.Live.Active) {
			continue
		}
		out = append(out, map[string]any{"nowplaying": np, "branding": publicBranding(st), "text": x.Text})
	}
	return out
}

func publicBranding(st *model.Station) map[string]any {
	b := st.Branding
	base := "/api/public/" + st.ShortName + "/branding/"
	img := func(kind, v string) string {
		if v == "" {
			return ""
		}
		return base + kind + "?v=" + v
	}
	return map[string]any{"accent": cmp.Or(b.Accent, "#e4572e"), "logo": img("logo", b.Logo), "background": img("background", b.Background), "tagline": b.Tagline, "contacts": b.Contacts, "privacy": b.Privacy,
		"instagram": b.Instagram, "facebook": b.Facebook, "whatsapp": b.Whatsapp, "offline_message": b.OfflineMsg, "css": b.PublicCSS, "js": b.PublicJS, "notice": st.Privacy.On}
}
