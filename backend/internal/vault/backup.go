package vault

import (
	"encoding/base64"
	"errors"
	"io"
	"strconv"
	"strings"

	"filippo.io/age"
	"golang.org/x/crypto/chacha20poly1305"
)

// An encrypted backup is a file of the age program. Three things open it: the key of the server, the recovery code and
// the password. The last two are written the way age foresees for its extensions, so its program just ignores them.

// Way is one more way to open a backup.
type Way struct {
	Kind   string // Code or Password
	Box    *Box
	Opener string // from Lend
}

const stanza = "openregia.com/"

// WrapWithLabels closes the key of one file.
func (w Way) WrapWithLabels(fileKey []byte) ([]*age.Stanza, []string, error) {
	o, err := base64.StdEncoding.DecodeString(w.Opener)
	if err != nil || len(o) != chacha20poly1305.KeySize {
		return nil, nil, errors.New("the opener is damaged")
	}
	salt := random(16)
	a, err := chacha20poly1305.New(derive(o, salt, "backup", chacha20poly1305.KeySize))
	if err != nil {
		return nil, nil, err
	}
	e := base64.RawStdEncoding
	return []*age.Stanza{{Type: stanza + w.Kind,
		Args: []string{e.EncodeToString(w.Box.Salt), strconv.Itoa(int(w.Box.Time)), strconv.Itoa(int(w.Box.Memory)), e.EncodeToString(salt)},
		Body: a.Seal(nil, make([]byte, a.NonceSize()), fileKey, nil), // each file has its own key: the nonce never repeats
	}}, []string{"postquantum"}, nil // as strong as the other recipient: no public key is involved
}

func (w Way) Wrap(fileKey []byte) ([]*age.Stanza, error) {
	s, _, err := w.WrapWithLabels(fileKey)
	return s, err
}

// secret opens a backup with what a person types: a code or a password. Checking a password takes a while, on purpose: many files
// made with the same one ask for it once.
type secret struct {
	typed string
	seen  map[string][]byte
}

func (s *secret) Unwrap(l []*age.Stanza) ([]byte, error) {
	e := base64.RawStdEncoding
	for _, x := range l {
		kind := Code
		if x.Type == stanza+Password {
			kind = Password
		} else if x.Type != stanza+Code {
			continue
		}
		if len(x.Args) != 4 || len(x.Body) != 16+chacha20poly1305.Overhead {
			continue
		}
		salt, err1 := e.DecodeString(x.Args[0])
		t, err2 := strconv.ParseUint(x.Args[1], 10, 32)
		m, err3 := strconv.ParseUint(x.Args[2], 10, 32)
		own, err4 := e.DecodeString(x.Args[3])
		if errors.Join(err1, err2, err3, err4) != nil {
			continue
		}
		which := x.Type + strings.Join(x.Args[:3], " ")
		o, ok := s.seen[which]
		if !ok {
			if o, ok = (&Box{Salt: salt, Time: uint32(t), Memory: uint32(m)}).opener(kind, s.typed); !ok {
				continue
			}
			s.seen[which] = o
		}
		a, err := chacha20poly1305.New(derive(o, own, "backup", chacha20poly1305.KeySize))
		if err != nil {
			return nil, err
		}
		if k, err := a.Open(nil, make([]byte, a.NonceSize()), x.Body, nil); err == nil {
			return k, nil
		}
	}
	return nil, age.ErrIncorrectIdentity
}

// Encrypt writes a backup that opens with the key in use and in the other ways. Close writes its end: without it the
// backup is cut, and does not open.
func (v *Vault) Encrypt(w io.Writer, ways ...Way) (io.WriteCloser, error) {
	to := []age.Recipient{v.Current().identity.Recipient()}
	for _, x := range ways {
		to = append(to, x)
	}
	return age.Encrypt(w, to...)
}

// Opener opens backups with one of the keys, or with a code or a password typed by a person.
type Opener struct{ with []age.Identity }

func NewOpener(keys []*Key, typed string) *Opener {
	var with []age.Identity
	for _, k := range keys {
		with = append(with, k.identity)
	}
	if typed != "" {
		if k, err := ParseKey(typed); err == nil {
			with = append(with, k.identity)
		} else {
			with = append(with, &secret{typed, map[string][]byte{}})
		}
	}
	return &Opener{with}
}

// Open opens a backup. What it reads is whole and unchanged up to the end, or the reading stops with an error.
func (o *Opener) Open(r io.Reader) (io.Reader, error) {
	if len(o.with) == 0 {
		return nil, ErrWrong
	}
	out, err := age.Decrypt(r, o.with...)
	var none *age.NoIdentityMatchError
	if errors.As(err, &none) {
		return nil, ErrWrong
	}
	return out, err
}

// Decrypt opens one backup: see Opener.
func Decrypt(r io.Reader, keys []*Key, typed string) (io.Reader, error) {
	return NewOpener(keys, typed).Open(r)
}

// Encrypted recognizes the start of an encrypted backup.
func Encrypted(start []byte) bool {
	const magic = "age-encryption.org/v1\n"
	return len(start) >= len(magic) && string(start[:len(magic)]) == magic
}
