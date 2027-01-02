package api

import (
	"errors"
	"strconv"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The audience in the room. A hundred phones of a venue come from the same address: what each one does is counted by phone, and
// the limits by address are only there for who tries to break in.

func (s *Server) venueRoutes() {
	s.handle("GET", station+"/venue", "station:studio", "the_audience_in_the_room_now", venueDesk)
	s.handle("POST", station+"/venue/open", "station:studio", "begin_an_evening_with_the_audience", openVenue)
	s.handle("POST", station+"/venue/close", "station:studio", "end_the_evening_and_keep_the_totals", closeVenue)
	s.handle("POST", station+"/venue/rules", "station:studio", "who_can_take_part_in_the_evening", ruleVenue)
	s.handle("POST", station+"/venue/question", "station:studio", "ask_the_room_a_question", askVenue)
	s.handle("POST", station+"/venue/question/close", "station:studio", "close_the_question_or_take_it_away", stopVenueQuestion)
	s.handle("POST", station+"/venue/messages", "station:studio", "show_the_messages_of_the_room_or_not", passVenue)
	s.handle("DELETE", station+"/venue/nights/{id}", "station:studio", "delete_the_totals_of_an_evening", dropVenueNight)
}

func (s *Server) publicVenue(pub func(method, sub, summary string, open bool, fn Handler)) {
	pub("POST", "/venue/enter", "come_in_with_the_code_of_the_screen", true, s.venueEnter)
	pub("GET", "/venue/here/{token}", "what_a_phone_in_the_room_sees", true, s.venueHere)
	pub("POST", "/venue/vote", "a_vote_from_the_room", true, s.venueVote)
	pub("POST", "/venue/clap", "applause_from_the_room", true, s.venueClap)
	pub("POST", "/venue/message", "a_message_from_the_room", true, s.venueMessage)
	pub("GET", "/venue/screen/{key}", "the_code_on_the_screen_of_the_venue", true, s.venueCode)
	pub("GET", "/venue/screen/{key}/events", "what_the_screen_of_the_venue_shows", true, s.venueScreen)
}

// ---------------------------------------------------------------- the staff

func venueDesk(c *Ctx) error {
	nights := []model.VenueNight{}
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(100).Find(&nights).Error; err != nil {
		return err
	}
	return c.JSON(map[string]any{"now": c.App.Engine(c.Station.ID).VenueDesk(), "nights": nights})
}

func openVenue(c *Ctx) error {
	var in struct{ Home, Write bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).OpenVenue(in.Home, in.Write); err != nil {
		return err
	}
	c.Audit("action", "audience_in_the_room", c.Station.ID, i18n.Note("an_evening_began"), nil)
	return venueDesk(c)
}

func closeVenue(c *Ctx) error {
	n, err := c.App.Engine(c.Station.ID).CloseVenue(true)
	if err != nil {
		return err
	}
	c.Audit("action", "audience_in_the_room", c.Station.ID, i18n.Note("an_evening_ended"), nil)
	return c.JSON(n)
}

func ruleVenue(c *Ctx) error {
	var in struct{ Home, Write *bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).SetVenue(in.Home, in.Write); err != nil {
		return err
	}
	return venueDesk(c)
}

func askVenue(c *Ctx) error {
	var in struct {
		Text    string
		Choices []string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).AskVenue(in.Text, in.Choices); err != nil {
		return err
	}
	return c.OK()
}

func stopVenueQuestion(c *Ctx) error {
	var in struct{ Away bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).StopVenueQuestion(in.Away); err != nil {
		return err
	}
	return c.OK()
}

func passVenue(c *Ctx) error {
	var in struct {
		IDs        []uint `json:"ids"`
		Yes, Quiet bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).PassVenue(in.IDs, in.Yes, in.Quiet); err != nil {
		return err
	}
	return c.OK()
}

func dropVenueNight(c *Ctx) error {
	r := c.DB.Where("id = ? AND station_id = ?", c.ID("id"), c.Station.ID).Delete(&model.VenueNight{})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return errNotFound
	}
	c.Audit("delete", "audience_in_the_room", c.ID("id"), "", nil)
	return c.OK()
}

// ---------------------------------------------------------------- the phones

// again tells a phone what to do: ask for the code once more, or stop.
func again(err error) error {
	switch {
	case errors.Is(err, core.ErrVenueEnter):
		return &Error{409, i18n.Err("write_the_code_that_is_on_the_screen"), "enter"}
	case errors.Is(err, core.ErrNoEvening):
		return &Error{409, core.ErrNoEvening, "over"}
	}
	return err
}

// phone lets through who has come in, at the pace of a person. The address counts only for those who guess.
func (s *Server) phone(c *Ctx, token string) error {
	if err := c.App.Engine(c.Station.ID).PhoneInVenue(token); err != nil {
		if errors.Is(err, core.ErrVenueEnter) && !s.limit.Allow("venue-wrong:"+c.Net(), 600, 10*time.Minute) {
			return errSlow
		}
		return again(err)
	}
	if !s.limit.Allow("venue-phone:"+token, 60, 10*time.Second) {
		return errSlow
	}
	return nil
}

func (s *Server) venueEnter(c *Ctx) error {
	var in struct{ Code, Token string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("venue-enter:"+c.Net(), core.VenueMost+1000, 10*time.Minute) { // a full room comes in from one address
		return errSlow
	}
	token, err := c.App.Engine(c.Station.ID).EnterVenue(in.Code, in.Token)
	if err != nil {
		return again(err)
	}
	return c.JSON(map[string]string{"token": token})
}

// venueHere also counts who is there: for as long as the page is open, and not a moment more.
func (s *Server) venueHere(c *Ctx) error {
	token := c.R.PathValue("token")
	if err := s.phone(c, token); err != nil {
		return err
	}
	e := c.App.Engine(c.Station.ID)
	leave, err := e.HereInVenue(token)
	if err != nil {
		return again(err)
	}
	defer leave()
	return s.sse(c, c.Station.ID, func(e *core.Event) bool { return e.Type == "venue" || e.Public && oneOf(e.Type, "next-vote", "quiz") }, func(send func(string, any)) {
		send("venue", e.Venue())
		send("next-vote", e.NextVote())
		send("quiz", core.QuizView(e.Quiz()))
	})
}

func (s *Server) venueVote(c *Ctx) error {
	var in struct {
		Token, To, ID string // To: question, next, quiz
		Choice        int
		Name, Text    string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := s.phone(c, in.Token); err != nil {
		return err
	}
	e, won := c.App.Engine(c.Station.ID), false
	var err error
	switch in.To {
	case "question":
		err = e.VoteInVenue(in.Token, number(in.ID), in.Choice)
	case "next":
		_, err = e.NextFromVenue(in.Token, in.ID, in.Choice)
	case "quiz":
		won, err = e.AnswerFromVenue(in.Token, number(in.ID), in.Name, in.Text)
	default:
		return errNotFound
	}
	if err != nil {
		return again(err)
	}
	return c.JSON(map[string]bool{"won": won})
}

func (s *Server) venueClap(c *Ctx) error {
	var in struct{ Token string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := s.phone(c, in.Token); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).ClapInVenue(in.Token); err != nil {
		return again(err)
	}
	return c.OK()
}

func (s *Server) venueMessage(c *Ctx) error {
	var in struct{ Token, Name, Text string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := s.phone(c, in.Token); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).WriteInVenue(in.Token, in.Name, in.Text); err != nil {
		return again(err)
	}
	return c.OK()
}

func number(s string) uint {
	n, _ := strconv.ParseUint(s, 10, 32)
	return uint(n)
}

// ---------------------------------------------------------------- the screen

// venueCode is asked for again by the screen when the code changes.
func (s *Server) venueCode(c *Ctx) error {
	if !s.limit.Allow("venue-screen:"+c.Net(), 120, 10*time.Minute) {
		return errSlow
	}
	e := c.App.Engine(c.Station.ID)
	code, left, ok := e.VenueCode(c.R.PathValue("key"))
	if !ok {
		return errNotFound
	}
	scheme := "http://"
	if c.App.Secure(c.R) {
		scheme = "https://"
	}
	where := c.R.Host + "/" + c.Station.ShortName + "/here"
	img, err := squareOf(scheme + where + "#" + code)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"code": code, "left": left.Milliseconds(), "image": img, "address": where, "station": c.Station.Name, "logo": publicBranding(c.Station)["logo"]})
}

func (s *Server) venueScreen(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	if _, _, ok := e.VenueCode(c.R.PathValue("key")); !ok {
		return errNotFound
	}
	return s.sse(c, c.Station.ID, func(e *core.Event) bool {
		return oneOf(e.Type, "venue", "venue-claps") || e.Public && oneOf(e.Type, "next-vote", "quiz", "nowplaying")
	}, func(send func(string, any)) {
		send("venue", e.Venue())
		send("nowplaying", e.NowPlaying())
		send("next-vote", e.NextVote())
		send("quiz", core.QuizView(e.Quiz()))
	})
}
