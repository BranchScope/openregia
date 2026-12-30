package vault

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// The two ways back when the file of the key is gone. Each one opens a copy of the key, kept with the database.
const (
	Code     = "code"     // made by OpenRegia, 130 random bits: nobody can guess it, so it needs no slow function
	Password = "password" // chosen by a person: Argon2id makes every attempt slow and heavy

	argonTime   = 3
	argonMemory = 64 << 10 // KiB
)

// Box is a copy of the key, closed with a code or with a password.
type Box struct {
	Salt   []byte `json:"salt"`
	Time   uint32 `json:"time,omitempty"` // of Argon2id, only for a password
	Memory uint32 `json:"memory,omitempty"`
	Data   []byte `json:"data"`
}

// letters leaves out I, L, O and U, which people mistake for others.
const letters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

const codeLen = 26 // characters of 5 bits, and two more to notice a mistake

func check(s string) string {
	h := sha256.Sum256([]byte(domain + "check " + s))
	return string([]byte{letters[h[0]&31], letters[h[1]&31]})
}

// NewCode makes a recovery code: seven groups of four characters.
func NewCode() string {
	b := make([]byte, codeLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		if err != nil {
			panic(err)
		}
		b[i] = letters[n.Int64()]
	}
	s := string(b) + check(string(b))
	var g []string
	for i := 0; i < len(s); i += 4 {
		g = append(g, s[i:i+4])
	}
	return strings.Join(g, "-")
}

// CleanCode reads a code as people write it. False: it cannot be one.
func CleanCode(s string) (string, bool) {
	s = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(letters, r):
			return r
		case r == 'O':
			return '0'
		case r == 'I', r == 'L':
			return '1'
		}
		return -1
	}, strings.ToUpper(s))
	if len(s) != codeLen+2 || check(s[:codeLen]) != s[codeLen:] {
		return "", false
	}
	return s[:codeLen], true
}

// opener is the key that opens a box: from a code, or from a password.
func (b *Box) opener(kind, secret string) ([]byte, bool) {
	if kind == Code {
		c, ok := CleanCode(secret)
		return derive([]byte(c), b.Salt, "recovery code", chacha20poly1305.KeySize), ok
	}
	if b.Time == 0 || b.Time > 20 || b.Memory < 8<<10 || b.Memory > 512<<10 || len(b.Salt) < 16 { // from a file somebody else could have written
		return nil, false
	}
	return argon2.IDKey([]byte(secret), b.Salt, b.Time, b.Memory, 1, chacha20poly1305.KeySize), true
}

// Lend closes a copy of the key with a code or a password. The second value is what opens it without asking again: every
// backup needs it, and it is kept sealed.
func (k *Key) Lend(kind, secret string) (*Box, string, bool) {
	b := &Box{Salt: random(16)}
	if kind == Password {
		b.Time, b.Memory = argonTime, argonMemory
	}
	o, ok := b.opener(kind, secret)
	if !ok {
		return nil, "", false
	}
	b.close(o, kind+" "+k.ID, []byte(k.text))
	return b, base64.StdEncoding.EncodeToString(o), true
}

// Relend closes this key too with a code or a password already in use, knowing only what it opens with.
func (k *Key) Relend(kind string, b *Box, opener string) *Box {
	o, _ := base64.StdEncoding.DecodeString(opener)
	n := &Box{Salt: b.Salt, Time: b.Time, Memory: b.Memory}
	n.close(o, kind+" "+k.ID, []byte(k.text))
	return n
}

func (b *Box) close(key []byte, about string, text []byte) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		panic(err) // only for a key of another length
	}
	n := random(a.NonceSize())
	b.Data = a.Seal(n, n, text, []byte(domain+about))
}

// Give opens the copy of the key with that number.
func (b *Box) Give(kind, id, secret string) (*Key, error) {
	if b == nil {
		return nil, ErrWrong
	}
	o, ok := b.opener(kind, secret)
	if !ok {
		return nil, ErrWrong
	}
	t, err := b.open(o, kind+" "+id)
	if err != nil {
		return nil, err
	}
	k, err := ParseKey(string(t))
	if err != nil || k.ID != id {
		return nil, ErrWrong
	}
	return k, nil
}

func (b *Box) open(key []byte, about string) ([]byte, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil || len(b.Data) < a.NonceSize()+a.Overhead() {
		return nil, ErrWrong
	}
	n := a.NonceSize()
	t, err := a.Open(nil, b.Data[:n], b.Data[n:], []byte(domain+about))
	if err != nil {
		return nil, ErrWrong
	}
	return t, nil
}

// Hand closes the key for another server that shares a secret with this one: long and random, not a password.
func (k *Key) Hand(secret string) *Box {
	b := &Box{Salt: random(16)}
	b.close(derive([]byte(secret), b.Salt, "second server", chacha20poly1305.KeySize), "second server", []byte(k.text))
	return b
}

// Take opens what Hand closed.
func (b *Box) Take(secret string) (*Key, error) {
	t, err := b.open(derive([]byte(secret), b.Salt, "second server", chacha20poly1305.KeySize), "second server")
	if err != nil {
		return nil, err
	}
	return ParseKey(string(t))
}
