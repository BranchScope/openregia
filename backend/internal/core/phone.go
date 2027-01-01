package core

import (
	"log/slog"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/phone"
)

// Phones are the numbers that can be called, one for each station that has it.
type Phones struct {
	// Ring gives a place in the studio to who calls, and says whether there is one.
	Ring func(station uint, c *phone.Call) bool
	// Tell is called when a line begins to work, or stops.
	Tell func(station uint)
	// Present is called when a DJ goes live: the guests who are already in their studio are in the show.
	Present func(dj uint)

	mu   sync.Mutex
	open map[uint]*openPhone
}

type openPhone struct {
	set  phone.Account
	line *phone.Line
}

// TendPhones opens the lines that should be open, and closes the others.
func (a *App) TendPhones() {
	want := map[uint]phone.Account{}
	if !a.Passive() && a.ctx.Err() == nil {
		var l []model.PhoneLine
		if err := a.DB.Where("is_enabled").Find(&l).Error; err != nil {
			slog.Warn("the phone lines cannot be read", "err", err)
			return
		}
		for _, x := range l {
			want[x.StationID] = phone.Account{Server: x.Server, Transport: x.Transport, User: x.User, Login: x.Login, Password: x.Password}
		}
	}
	p := &a.Phones
	p.mu.Lock()
	defer p.mu.Unlock()
	var closing sync.WaitGroup
	for id, o := range p.open {
		if now, ok := want[id]; !ok || !reflect.DeepEqual(now, o.set) {
			closing.Go(o.line.Close)
			delete(p.open, id)
		}
	}
	closing.Wait()
	for id, x := range want {
		if p.open[id] == nil {
			if p.open == nil {
				p.open = map[uint]*openPhone{}
			}
			p.open[id] = &openPhone{x, phone.Open(x, a.mayPhone, func(c *phone.Call) bool { return a.answer(id, c) }, func(phone.State) {
				if a.Phones.Tell != nil {
					go a.Phones.Tell(id)
				}
			})}
		}
	}
}

func (a *App) mayPhone(ip netip.Addr) error {
	if offLimits(ip) {
		return i18n.Err("this_address_leads_inside_the_server")
	}
	return nil
}

func (a *App) answer(station uint, c *phone.Call) bool {
	var x model.PhoneLine
	if a.Phones.Ring == nil || a.DB.Where("station_id = ? AND is_enabled", station).First(&x).Error != nil {
		return false
	}
	if c.Number == "" && x.RefuseAnon || c.Number != "" && slices.Contains(x.Blocked, digits(c.Number)) {
		return false
	}
	return a.Phones.Ring(station, c)
}

// PhoneState tells how the line of a station is doing. Zero when it is off.
func (a *App) PhoneState(station uint) (s phone.State) {
	a.Phones.mu.Lock()
	defer a.Phones.mu.Unlock()
	if o := a.Phones.open[station]; o != nil {
		return o.line.State()
	}
	return s
}

// digits leaves of a number what makes it that one.
func digits(n string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(" -./()", r) {
			return -1
		}
		return r
	}, strings.ToLower(n))
}

// BlockNumber refuses a number from now on.
func (a *App) BlockNumber(station uint, n string) error {
	var x model.PhoneLine
	if err := a.DB.Where("station_id = ?", station).First(&x).Error; err != nil {
		return err
	}
	x.Blocked = Numbers(append(x.Blocked, n))
	return a.DB.Model(&x).Select("Blocked").Updates(&x).Error
}

// Numbers cleans a list of phone numbers.
func Numbers(l []string) []string {
	out := []string{}
	for _, n := range l {
		if n = Clip(digits(OneLine(n)), 40); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out[max(0, len(out)-500):]
}

const phoneFresh = 2 * time.Second

// WaitPhone gives a line that has just been changed the time to say whether it works.
func (a *App) WaitPhone(station uint) phone.State {
	for end := time.Now().Add(3 * phoneFresh); ; time.Sleep(50 * time.Millisecond) {
		if s := a.PhoneState(station); !s.Since.IsZero() || time.Now().After(end) {
			return s
		}
	}
}
