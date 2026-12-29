package core

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"openregia/internal/model"
)

// Permessi globali e di stazione, con la descrizione mostrata nel gestionale.
var GlobalActions = [][2]string{
	{"settings", "Modificare le impostazioni di sistema"},
	{"stations", "Creare, modificare ed eliminare le stazioni"},
	{"users", "Gestire utenti e ruoli"},
	{"storage", "Gestire gli archivi"},
	{"backups", "Gestire i backup"},
	{"custom_fields", "Gestire i campi personalizzati"},
	{"logs", "Vedere log e registro attività"},
}

var StationActions = [][2]string{
	{"view", "Vedere la stazione"},
	{"reports", "Vedere i report"},
	{"logs", "Vedere i log"},
	{"profile", "Modificare profilo e aspetto"},
	{"broadcast", "Avviare, fermare e saltare brani"},
	{"streamers", "Gestire i DJ"},
	{"mounts", "Gestire punti di ascolto e HLS"},
	{"relays", "Gestire i relay"},
	{"media", "Gestire la musica"},
	{"playlists", "Gestire playlist e palinsesto"},
	{"webhooks", "Gestire le integrazioni"},
	{"podcasts", "Gestire i podcast"},
	{"studio", "Usare lo studio (diretta dal browser e messaggi)"},
}

func Token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func HashToken(t string) string { s := sha256.Sum256([]byte(t)); return hex.EncodeToString(s[:]) }

var hashSlots = make(chan struct{}, 4) // limita la memoria usata da molti login contemporanei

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
		return errors.New("La password deve avere almeno 8 caratteri")
	}
	return nil
}

// ---------------------------------------------------------------- permessi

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
			if p.StationID == station && (slices.Contains(p.Actions, "all") || slices.Contains(p.Actions, action) || (action == "view" && len(p.Actions) > 0)) {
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

// ---------------------------------------------------------------- sessioni

const (
	SessionTTL     = 14 * 24 * time.Hour
	sessionPending = 10 * time.Minute // in attesa del secondo fattore
)

func (a *App) NewSession(u *model.User, ip, ua string, full bool) (string, error) {
	t := Token(32)
	now := time.Now()
	ttl := SessionTTL
	if !full {
		ttl = sessionPending
	}
	if len(ua) > 250 {
		ua = ua[:250]
	}
	s := &model.Session{ID: HashToken(t), UserID: u.ID, TwoFAOk: full, IP: ip, UserAgent: ua, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(ttl)}
	return t, a.DB.Create(s).Error
}

func (a *App) SessionByToken(t string) (*model.Session, error) {
	if t == "" {
		return nil, errors.New("sessione mancante")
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
	id, secret, ok := strings.Cut(key, ":")
	if !ok {
		return nil, errors.New("chiave API non valida")
	}
	var k model.ApiKey
	if err := a.DB.First(&k, "id = ?", id).Error; err != nil {
		return nil, errors.New("chiave API non valida")
	}
	if subtle.ConstantTimeCompare([]byte(k.Hash), []byte(HashToken(secret))) != 1 {
		return nil, errors.New("chiave API non valida")
	}
	if k.LastUsed == nil || time.Since(*k.LastUsed) > time.Minute {
		a.DB.Model(&k).Update("last_used", time.Now())
	}
	return a.UserByID(k.UserID)
}

// ---------------------------------------------------------------- limite ai tentativi

type Limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

// Allow permette al massimo n azioni per finestra per ogni chiave.
func (l *Limiter) Allow(key string, n int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	now := time.Now()
	if len(l.hits) > 20000 {
		for k, v := range l.hits {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > time.Hour {
				delete(l.hits, k)
			}
		}
	}
	h := l.hits[key]
	for len(h) > 0 && now.Sub(h[0]) > window {
		h = h[1:]
	}
	if len(h) >= n {
		l.hits[key] = h
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

func (l *Limiter) Reset(key string) { l.mu.Lock(); delete(l.hits, key); l.mu.Unlock() }

// Covers dice se u possiede già tutti i permessi dei ruoli indicati: solo allora può assegnarli o modificare chi li ha.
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
