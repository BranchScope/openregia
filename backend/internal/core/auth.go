package core

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Global and station permissions, with the description shown in the management area.
var GlobalActions = [][2]string{
	{"settings", i18n.Note("change_the_system_settings")},
	{"stations", i18n.Note("create_edit_and_delete_stations")},
	{"users", i18n.Note("manage_users_and_roles")},
	{"storage", i18n.Note("manage_storage")},
	{"backups", i18n.Note("manage_backups")},
	{"custom_fields", i18n.Note("manage_custom_fields")},
	{"logs", i18n.Note("see_logs_and_activity")},
}

var StationActions = [][2]string{
	{"view", i18n.Note("see_the_station")},
	{"reports", i18n.Note("see_reports")},
	{"logs", i18n.Note("see_logs")},
	{"profile", i18n.Note("edit_profile_and_branding")},
	{"broadcast", i18n.Note("start_stop_and_skip_tracks")},
	{"streamers", i18n.Note("manage_djs")},
	{"mounts", i18n.Note("manage_streams_and_hls")},
	{"relays", i18n.Note("manage_relays")},
	{"media", i18n.Note("manage_music")},
	{"playlists", i18n.Note("manage_playlists_and_schedule")},
	{"webhooks", i18n.Note("manage_integrations")},
	{"podcasts", i18n.Note("manage_podcasts")},
	{"studio", i18n.Note("use_the_studio_live")},
	{"record", i18n.Note("hear_the_recording_of_everything_on_air")},
	{"practice", i18n.Note("practice_in_the_studio_nobody_hears")}, // who uses the studio, or manages the DJs, can too
	{"room", i18n.Note("keep_order_in_the_room")},
	{"privacy", i18n.Note("find_and_delete_the_data_of_a_person")},
}

func Token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func HashToken(t string) string { s := sha256.Sum256([]byte(t)); return hex.EncodeToString(s[:]) }

var hashSlots = make(chan struct{}, 4) // limits the memory used by many sign-ins at once

func HashPassword(p string) string {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	k := argon2.IDKey([]byte(p), salt, 2, 19*1024, 1, 32)
	return "argon2id$2$19456$1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(k)
}

func CheckPassword(hash, p string) bool {
	var t, m uint32
	var par uint8
	f := strings.Split(hash, "$")
	if len(f) != 6 || f[0] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscan(f[1], &t); err != nil {
		return false
	}
	fmt.Sscan(f[2], &m)
	fmt.Sscan(f[3], &par)
	salt, e1 := base64.RawStdEncoding.DecodeString(f[4])
	want, e2 := base64.RawStdEncoding.DecodeString(f[5])
	if e1 != nil || e2 != nil {
		return false
	}
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return subtle.ConstantTimeCompare(argon2.IDKey([]byte(p), salt, t, m, par, uint32(len(want))), want) == 1
}

func ValidPassword(p string) error {
	if len([]rune(p)) < 8 {
		return i18n.Err("the_password_needs_at_least_8")
	}
	return nil
}

// ---------------------------------------------------------------- permissions

func IsSuper(u *model.User) bool {
	return u != nil && slices.ContainsFunc(u.Roles, func(r model.Role) bool { return r.IsSuper })
}

func CanGlobal(u *model.User, action string) bool {
	if u == nil {
		return false
	}
	for _, r := range u.Roles {
		if r.IsSuper || slices.Contains(r.Global, action) {
			return true
		}
	}
	return false
}

func CanStation(u *model.User, station uint, action string) bool {
	if u == nil {
		return false
	}
	if CanGlobal(u, "stations") {
		return true
	}
	for _, r := range u.Roles {
		for _, p := range r.Permissions {
			if p.StationID == station && (slices.Contains(p.Actions, "all") || slices.Contains(p.Actions, action) || action == "view" && slices.ContainsFunc(p.Actions, func(a string) bool { return a != "room" }) || action == "practice" && (slices.Contains(p.Actions, "studio") || slices.Contains(p.Actions, "streamers"))) { // who only keeps order in the room sees nothing else
				return true
			}
		}
	}
	return false
}

func (a *App) UserByID(id uint) (*model.User, error) {
	var u model.User
	if err := a.DB.Preload("Roles.Permissions").First(&u, id).Error; err != nil {
		return nil, err
	}
	u.IsSuperRole = IsSuper(&u)
	return &u, nil
}

// ---------------------------------------------------------------- sessions

const (
	SessionTTL     = 14 * 24 * time.Hour
	sessionPending = 10 * time.Minute // waiting for the second factor
)

func (a *App) NewSession(u *model.User, ip, ua string, full bool) (string, error) {
	t := Token(32)
	now := time.Now()
	ttl := SessionTTL
	if !full {
		ttl = sessionPending
	}
	s := &model.Session{ID: HashToken(t), UserID: u.ID, TwoFAOk: full, IP: ip, UserAgent: Clip(Clean(ua), 250), CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(ttl)}
	return t, a.DB.Create(s).Error
}

func (a *App) SessionByToken(t string) (*model.Session, error) {
	if t == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var s model.Session
	if err := a.DB.First(&s, "id = ? AND expires_at > ?", HashToken(t), time.Now()).Error; err != nil {
		return nil, err
	}
	if s.TwoFAOk && time.Since(s.LastSeen) > 5*time.Minute {
		now := time.Now()
		a.DB.Model(&s).Updates(map[string]any{"last_seen": now, "expires_at": now.Add(SessionTTL)})
	}
	return &s, nil
}

func (a *App) UserByAPIKey(key string) (*model.User, error) {
	id, secret, _ := strings.Cut(key, ":")
	var k model.ApiKey
	if err := a.DB.First(&k, "id = ?", id).Error; err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(k.Hash), []byte(HashToken(secret))) != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	if k.LastUsed == nil || time.Since(*k.LastUsed) > time.Minute {
		a.DB.Model(&k).Update("last_used", time.Now())
	}
	return a.UserByID(k.UserID)
}

// ---------------------------------------------------------------- limit on attempts

type Limiter struct {
	mu    sync.Mutex
	hits  map[string]*tries
	swept time.Time
}

type tries struct {
	at     []time.Time
	window time.Duration
}

// Allow lets each key through at most n times per window.
func (l *Limiter) Allow(key string, n int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string]*tries{}
	}
	now := time.Now()
	if len(l.hits) > 20000 && now.Sub(l.swept) > 10*time.Second { // not at every request: it would be what slows the server down
		l.swept = now
		for k, v := range l.hits {
			if len(v.at) == 0 || now.Sub(v.at[len(v.at)-1]) > v.window {
				delete(l.hits, k)
			}
		}
	}
	h := l.hits[key]
	if h == nil {
		h = &tries{}
		l.hits[key] = h
	}
	h.window = window
	for len(h.at) > 0 && now.Sub(h.at[0]) > window {
		h.at = h.at[1:]
	}
	if len(h.at) >= n {
		return false
	}
	h.at = append(h.at, now)
	return true
}

// NetOf is what attempts are counted by. Whoever has an IPv6 address has billions of them, all with the same first half.
func NetOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap().WithZone(""); a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

func (l *Limiter) Reset(key string) { l.mu.Lock(); delete(l.hits, key); l.mu.Unlock() }

// Covers tells whether u already has every permission of the given roles: only then can u assign them or edit someone who has them.
func Covers(u *model.User, roles []model.Role) bool {
	if IsSuper(u) {
		return true
	}
	for _, r := range roles {
		if r.IsSuper {
			return false
		}
		for _, g := range r.Global {
			if !CanGlobal(u, g) {
				return false
			}
		}
		for _, p := range r.Permissions {
			for _, a := range p.Actions {
				if !CanStation(u, p.StationID, a) {
					return false
				}
			}
		}
	}
	return true
}
