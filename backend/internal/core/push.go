package core

import (
	"bytes"
	"cmp"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// Alerts on the phones and computers of the listeners: Web Push, the standard that browsers use. The messages go through
// the service of each browser (Google, Apple, Mozilla, Microsoft), which carries them without being able to read them.

type pushKey struct {
	mu   sync.Mutex
	priv *ecdsa.PrivateKey
	pub  string
}

var b64 = base64.RawURLEncoding

// pushHosts are the services of the browsers. Anybody can register an address, so OpenRegia writes only to these.
var pushHosts = append([]string{"fcm.googleapis.com", "push.services.mozilla.com", "push.apple.com", "notify.windows.com"}, strings.Fields(os.Getenv("PUSH_HOSTS"))...)

func PushAllowed(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 1000 || u.User != nil {
		return false
	}
	return slices.ContainsFunc(pushHosts, func(h string) bool {
		if name, ok := strings.CutPrefix(h, "http://"); ok { // only for the tests
			return u.Scheme == "http" && u.Host == name
		}
		return u.Scheme == "https" && u.Port() == "" && (u.Host == h || strings.HasSuffix(u.Host, "."+h))
	})
}

// PushKey is the key that tells the browsers who is writing: made once, then kept with the settings.
func (a *App) PushKey() (string, error) {
	a.push.mu.Lock()
	defer a.push.mu.Unlock()
	if a.push.priv != nil {
		return a.push.pub, nil
	}
	var raw struct {
		Private string `json:"private"`
	}
	var row model.SettingRow
	if a.DB.Where("key = 'push'").Limit(1).Find(&row).RowsAffected > 0 {
		_ = json.Unmarshal(row.Value, &raw)
		if raw.Private, _ = a.Keys.Open("push.private", raw.Private); vault.Locked(raw.Private) {
			return "", i18n.Err("a_key_is_locked") // a new one would leave out every phone that has said yes
		}
	}
	b, _ := b64.DecodeString(raw.Private)
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
	if err != nil {
		if k, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			return "", err
		}
		if b, err = k.Bytes(); err != nil {
			return "", err
		}
		if err := putRow(a.DB, "push", map[string]string{"private": a.Keys.Seal("push.private", b64.EncodeToString(b))}); err != nil {
			return "", err
		}
	}
	p, err := k.PublicKey.Bytes()
	if err != nil {
		return "", err
	}
	a.push.priv, a.push.pub = k, b64.EncodeToString(p)
	return a.push.pub, nil
}

// seal encrypts a message for one browser (RFC 8291, with the format of RFC 8188).
func seal(msg []byte, key, auth string, mine *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	kb, err := b64.DecodeString(strings.TrimRight(key, "="))
	if err != nil {
		return nil, err
	}
	secret, err := b64.DecodeString(strings.TrimRight(auth, "="))
	if err != nil {
		return nil, err
	}
	theirs, err := ecdh.P256().NewPublicKey(kb)
	if err != nil {
		return nil, err
	}
	shared, err := mine.ECDH(theirs)
	if err != nil {
		return nil, err
	}
	pub := mine.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, secret, "WebPush: info\x00"+string(kb)+string(pub), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	out := append(slices.Clone(salt), 0, 0, 0, 0, byte(len(pub)))
	binary.BigEndian.PutUint32(out[16:], 4096)
	out = append(out, pub...)
	return gcm.Seal(out, nonce, append(slices.Clone(msg), 2), nil), nil
}

// pushToken signs who is writing, for one service.
func (a *App) pushToken(endpoint string) (string, error) {
	pub, err := a.PushKey()
	if err != nil {
		return "", err
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	me := a.Settings().BaseURL // some services want to know whom to write to about problems
	if !strings.HasPrefix(me, "https://") {
		me = "https://github.com/BranchScope/openregia"
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	body, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": me})
	text := head + "." + b64.EncodeToString(body)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, a.push.priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + text + "." + b64.EncodeToString(sig) + ", k=" + pub, nil
}

// PushMessage is what the page's service worker shows.
type PushMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Icon  string `json:"icon"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`             // a new alert takes the place of the old one with the same tag
	Alarm bool   `json:"alarm,omitempty"` // it stays until they touch it
	Again bool   `json:"again,omitempty"` // it rings even when it takes the place of another one

	Life time.Duration `json:"-"` // how long it may wait for a phone that is off. 0: half an hour
}

// sendPush delivers a message to one browser. gone: it does not want alerts anymore.
func (a *App) sendPush(s *model.PushSub, m PushMessage) (gone bool, err error) {
	if !PushAllowed(s.Endpoint) {
		return true, nil
	}
	b, _ := json.Marshal(m)
	mine, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return false, err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	if b, err = seal(b, s.Key, s.Auth, mine, salt); err != nil {
		return true, err // keys that make no sense
	}
	token, err := a.pushToken(s.Endpoint)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(a.ctx, http.MethodPost, s.Endpoint, bytes.NewReader(b))
	if err != nil {
		return true, err
	}
	for k, v := range map[string]string{"Authorization": token, "Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream", "TTL": strconv.Itoa(int(cmp.Or(m.Life, 30*time.Minute).Seconds())), "Urgency": "high"} {
		req.Header.Set(k, v)
	}
	res, err := a.HTTP.Do(req)
	if err != nil {
		return false, i18n.Err("the_platform_does_not_answer")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return true, nil
	case res.StatusCode >= 300:
		return false, errors.New("the service of the browser answered " + res.Status)
	}
	return false, nil
}

// alert writes to whoever asked to know when a show starts, each in their own language.
func (a *App) alert(st *model.Station, sh *model.Show) {
	defer caught("push")
	id := utoa(sh.ID)
	a.tell(st.ID, followsShow, sh.ID, func(lang string) PushMessage {
		return PushMessage{Title: sh.Name, Body: i18n.T(lang, "on_air_now_on_station", "station", st.Name), Icon: "/api/public/" + st.ShortName + "/shows/" + id + "/art.jpg", URL: "/" + st.ShortName + "/show/" + id, Tag: "show-" + id}
	})
}

const (
	followsShow  = "station_id = ? AND shows @> ?::jsonb"
	followsEvent = "station_id = ? AND events @> ?::jsonb"
	followsNone  = "coalesce(shows, '[]') IN ('[]', 'null') AND coalesce(events, '[]') IN ('[]', 'null')"
)

// tell sends a message to everybody who follows something.
func (a *App) tell(station uint, follows string, id uint, message func(lang string) PushMessage) {
	var subs []model.PushSub
	a.DB.Where(follows, station, "["+utoa(id)+"]").Find(&subs)
	if len(subs) == 0 {
		return
	}
	var wg sync.WaitGroup
	room := make(chan struct{}, 16)
	var mu sync.Mutex
	sent, lost := 0, []uint{}
	for i := range subs {
		s := &subs[i]
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			gone, err := a.sendPush(s, message(s.Locale))
			mu.Lock()
			defer mu.Unlock()
			if gone {
				lost = append(lost, s.ID)
			} else if err == nil {
				sent++
			}
		})
	}
	wg.Wait()
	if len(lost) > 0 {
		a.DB.Delete(&model.PushSub{}, lost)
	}
	slog.Info("alerts sent", "station", station, "about", message("en").Tag, "sent", sent, "gone", len(lost))
}
