// Package vault keeps the secrets of the radio: stream keys, tokens, passwords of other services, whole backups.
//
// Everything opens with one key, a file that stays outside of the database and of the backups. It is a key of the
// age program (age-encryption.org), so an encrypted backup opens without OpenRegia too. The key that seals the single
// secrets in the database is derived from it.
//
// Losing the file is not the end: a recovery code and a password, both chosen in the control panel, open a copy of the
// key that travels with the database and with every backup. See docs/encryption.md.
package vault

import (
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	domain  = "openregia.com/v1/" // what a derived key is for: the same key never does two jobs
	prefix  = "enc1:"
	keyFile = "openregia.key"
)

var (
	b64    = base64.RawURLEncoding
	sealed = regexp.MustCompile(`^enc1:([0-9a-f]{12}):[A-Za-z0-9_-]{54,}$`) // nonce and authentication take 40 bytes

	ErrWrong = errors.New("the key, the code or the password is wrong")
)

// Key opens everything that was sealed with it.
type Key struct {
	ID       string // says which key sealed a text, and nothing about the key
	identity *age.HybridIdentity
	text     string
	aead     cipher.AEAD
}

func derive(secret, salt []byte, what string, n int) []byte {
	k, err := hkdf.Key(sha256.New, secret, salt, domain+what, n)
	if err != nil {
		panic(err) // only for more than 255 blocks
	}
	return k
}

// NewKey makes a key that nobody has ever seen.
func NewKey() (*Key, error) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, err
	}
	return ParseKey(id.String())
}

// ParseKey reads a key from its text, with or without the comments of its file.
func ParseKey(text string) (*Key, error) {
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); l == "" || l[0] == '#' {
			continue
		}
		id, err := age.ParseHybridIdentity(l)
		if err != nil {
			return nil, ErrWrong
		}
		t := id.String()
		aead, err := chacha20poly1305.NewX(derive([]byte(t), nil, "database", chacha20poly1305.KeySize))
		if err != nil {
			return nil, err
		}
		return &Key{ID: hex.EncodeToString(derive([]byte(t), nil, "id", 6)), identity: id, text: t, aead: aead}, nil
	}
	return nil, ErrWrong
}

// Text is the key itself: whoever reads it opens everything.
func (k *Key) Text() string { return k.text }

// File is the key as it is kept, with an explanation for who finds it.
func (k *Key) File() []byte {
	return fmt.Appendf(nil, `# The key of this OpenRegia, made on %s. Its number is %s.
# It opens the stream keys, the tokens and the encrypted backups: keep a copy where nobody else can read it.
# A backup opens with the age program too: age -d -i openregia.key BACKUP.tar.gz.age > backup.tar.gz
%s
`, time.Now().Format(time.DateOnly), k.ID, k.text)
}

// Vault holds the key in use and the ones used before.
type Vault struct {
	mu   sync.RWMutex
	dir  string
	keys map[string]*Key
	cur  *Key
	Made bool // there was no key: this one is new
}

// Open reads the keys kept in a folder. The first time it makes one.
func Open(dir string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	v := &Vault{dir: dir, keys: map[string]*Key{}}
	old, _ := filepath.Glob(filepath.Join(dir, "old-*.key"))
	for _, p := range old {
		if b, err := os.ReadFile(p); err == nil {
			if k, err := ParseKey(string(b)); err == nil {
				v.keys[k.ID] = k
			}
		}
	}
	p := filepath.Join(dir, keyFile)
	b, err := os.ReadFile(p)
	switch {
	case err == nil:
		k, err := ParseKey(string(b))
		if err == nil {
			v.cur, v.keys[k.ID] = k, k
			return v, nil
		}
		// A damaged key is kept: perhaps somebody can still repair it. The radio goes on with a new one.
		if err := os.Rename(p, filepath.Join(dir, "damaged-"+time.Now().Format("20060102-150405")+".key")); err != nil {
			return nil, err
		}
	case !errors.Is(err, fs.ErrNotExist): // it is there but cannot be read: a new one must not take its place
		return nil, err
	}
	k, err := NewKey()
	if err != nil {
		return nil, err
	}
	v.Made = true
	return v, v.Use(k)
}

// write puts a file in its place only when it is whole and on the disk.
func write(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".key-*") // 0600 from the start
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Use makes a key the one that seals from now on. The one before goes on opening what it sealed.
func (v *Vault) Use(k *Key) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.cur != nil && v.cur.ID != k.ID {
		if err := write(filepath.Join(v.dir, "old-"+v.cur.ID+".key"), v.cur.File()); err != nil {
			return err
		}
	}
	if err := write(filepath.Join(v.dir, keyFile), k.File()); err != nil {
		return err
	}
	v.cur, v.keys[k.ID] = k, k
	return nil
}

// Add keeps a key only to open what it sealed.
func (v *Vault) Add(k *Key) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.keys[k.ID] != nil {
		return nil
	}
	if err := write(filepath.Join(v.dir, "old-"+k.ID+".key"), k.File()); err != nil {
		return err
	}
	v.keys[k.ID] = k
	return nil
}

// Bring takes the keys that another folder holds, if any, and empties it. It is for a vault just made, which has sealed nothing.
func (v *Vault) Bring(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, keyFile)); err != nil {
		return nil
	}
	from, err := Open(dir)
	if err != nil {
		return err
	}
	for _, k := range from.Keys() {
		if err := v.Add(k); err != nil {
			return err
		}
	}
	made := v.Current().ID
	if err := v.Use(from.Current()); err != nil {
		return err
	}
	v.Made = false
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.keys, made)
	return errors.Join(os.Remove(filepath.Join(v.dir, "old-"+made+".key")), os.RemoveAll(dir))
}

// Current is the key that seals.
func (v *Vault) Current() *Key {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.cur
}

// Keys are all the keys at hand.
func (v *Vault) Keys() []*Key {
	v.mu.RLock()
	defer v.mu.RUnlock()
	l := make([]*Key, 0, len(v.keys))
	for _, k := range v.keys {
		l = append(l, k)
	}
	return l
}

func (v *Vault) key(id string) *Key {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.keys[id]
}

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // it never fails: the program stops instead
	return b
}

// Seal encrypts a text for one place, such as "live_videos.key". Copied elsewhere, it does not open.
func (v *Vault) Seal(place, text string) string {
	if text == "" {
		return ""
	}
	if id := KeyOf(text); id != "" && v.key(id) == nil {
		return text // still locked: it goes back as it was
	}
	k := v.Current()
	n := random(chacha20poly1305.NonceSizeX)
	return prefix + k.ID + ":" + b64.EncodeToString(k.aead.Seal(n, n, []byte(text), about(k.ID, place)))
}

func about(id, place string) []byte { return []byte(prefix + id + "|" + place) }

// Open gives back the text. What was never sealed comes back as it is; what needs a key that is not here stays locked,
// and comes back sealed: see Locked.
func (v *Vault) Open(place, s string) (string, error) {
	id := KeyOf(s)
	if id == "" {
		return s, nil
	}
	k := v.key(id)
	if k == nil {
		return s, nil
	}
	b, err := b64.DecodeString(s[len(prefix)+len(id)+1:])
	if err != nil {
		return "", ErrWrong
	}
	n := chacha20poly1305.NonceSizeX
	t, err := k.aead.Open(nil, b[:n], b[n:], about(id, place))
	if err != nil {
		return "", fmt.Errorf("%s: %w", place, ErrWrong)
	}
	return string(t), nil
}

// KeyOf says which key sealed a text. Empty: it is not sealed.
func KeyOf(s string) string {
	if !strings.HasPrefix(s, prefix) {
		return ""
	}
	if m := sealed.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// Locked tells whether a secret read from the database is still sealed, because its key is not here.
func Locked(s string) bool { return KeyOf(s) != "" }
