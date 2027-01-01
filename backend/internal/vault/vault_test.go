package vault

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
)

func open(t *testing.T, dir string) *Vault {
	t.Helper()
	v, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSeal(t *testing.T) {
	dir := t.TempDir()
	v := open(t, dir)
	s := v.Seal("live_videos.key", "abcd-1234")
	if !Locked(s) || strings.Contains(s, "abcd") || v.Seal("live_videos.key", "abcd-1234") == s {
		t.Fatal("not sealed, or twice the same:", s)
	}
	if got, err := v.Open("live_videos.key", s); err != nil || got != "abcd-1234" {
		t.Fatal(got, err)
	}
	if _, err := v.Open("bot_accounts.token", s); !errors.Is(err, ErrWrong) {
		t.Fatal("a secret moved to another place must not open")
	}
	b := []byte(s)
	if i := len(b) - 5; b[i] == 'B' { // another letter of base64: with any other sign it would be a text, not a changed secret
		b[i] = 'C'
	} else {
		b[i] = 'B'
	}
	if _, err := v.Open("live_videos.key", string(b)); err == nil {
		t.Fatal("a changed secret must not open")
	}
	if v.Seal("x", "") != "" {
		t.Fatal("nothing stays nothing")
	}
	if got, _ := v.Open("x", "enc1:hello"); got != "enc1:hello" || Locked(got) {
		t.Fatal("this is just a text")
	}
	w := open(t, dir)
	if got, err := w.Open("live_videos.key", s); err != nil || got != "abcd-1234" || w.Made {
		t.Fatal("the key must be the same after a restart:", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, keyFile)); fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
}

func TestLockedGoesBackAsItWas(t *testing.T) {
	a, b := open(t, t.TempDir()), open(t, t.TempDir())
	s := a.Seal("p", "secret")
	got, err := b.Open("p", s)
	if err != nil || got != s || !Locked(got) || b.Seal("p", got) != s {
		t.Fatal(got, err)
	}
	if err := b.Add(a.Current()); err != nil {
		t.Fatal(err)
	}
	if got, _ = b.Open("p", s); got != "secret" || b.Current().ID == a.Current().ID {
		t.Fatal(got)
	}
	// Somebody types the text of a sealed secret as if it were a password: it is one, and is sealed as such.
	if x, _ := b.Open("p", b.Seal("p", s)); x != s {
		t.Fatal(x)
	}
}

func TestChangeKey(t *testing.T) {
	dir := t.TempDir()
	v := open(t, dir)
	s := v.Seal("p", "secret")
	k, _ := NewKey()
	if err := v.Use(k); err != nil {
		t.Fatal(err)
	}
	w := open(t, dir)
	if got, _ := w.Open("p", s); got != "secret" || w.Current().ID != k.ID {
		t.Fatal(got)
	}
}

func TestBring(t *testing.T) {
	old, dir := t.TempDir(), t.TempDir()
	v := open(t, old)
	s := v.Seal("p", "secret")
	w := open(t, dir)
	if err := w.Bring(old); err != nil {
		t.Fatal(err)
	}
	for _, x := range []*Vault{w, open(t, dir)} {
		if got, _ := x.Open("p", s); got != "secret" || x.Current().ID != v.Current().ID || len(x.Keys()) != 1 {
			t.Fatal(got, len(x.Keys()))
		}
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the key must not stay in two places")
	}
	if err := w.Bring(t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func TestDamagedKey(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	if err := os.WriteFile(filepath.Join(dir, keyFile), []byte("AGE-SECRET-KEY-PQ-1QQQ"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := open(t, dir)
	if l, _ := filepath.Glob(filepath.Join(dir, "damaged-*")); !v.Made || len(l) != 1 {
		t.Fatal("the damaged key must stay, and a new one take its place", l)
	}
}

func TestWaysBack(t *testing.T) {
	k, _ := NewKey()
	code := NewCode()
	if len(code) != 34 {
		t.Fatal(code)
	}
	for kind, s := range map[string]string{Code: code, Password: "a long password of mine"} {
		b, _, ok := k.Lend(kind, s)
		if !ok {
			t.Fatal(kind)
		}
		if got, err := b.Give(kind, k.ID, s); err != nil || got.Text() != k.Text() {
			t.Fatal(kind, err)
		}
		if _, err := b.Give(kind, k.ID, NewCode()); !errors.Is(err, ErrWrong) {
			t.Fatal("a wrong one must not open")
		}
	}
	b, _, _ := k.Lend(Code, code)
	if _, err := b.Give(Code, k.ID, " "+strings.ToLower(strings.NewReplacer("-", " ", "0", "o", "1", "l").Replace(code))+"\n"); err != nil {
		t.Fatal("as people write it:", err)
	}
	wrong := []byte(code)
	wrong[0] = letters[(strings.IndexByte(letters, wrong[0])+1)%32]
	if _, ok := CleanCode(string(wrong)); ok {
		t.Log("one mistake in a thousand passes the check, and then the code does not open")
	}
	h := k.Hand("the key of the two servers")
	if got, err := h.Take("the key of the two servers"); err != nil || got.ID != k.ID {
		t.Fatal(err)
	}
	if _, err := h.Take("another"); err == nil {
		t.Fatal("another secret opened it")
	}
}

func TestBackup(t *testing.T) {
	v := open(t, t.TempDir())
	code, pass := NewCode(), "a long password of mine"
	var ways []Way
	for kind, s := range map[string]string{Code: code, Password: pass} {
		b, o, _ := v.Current().Lend(kind, s)
		ways = append(ways, Way{kind, b, o})
	}
	text := bytes.Repeat([]byte("the whole radio "), 20_000)
	var file bytes.Buffer
	w, err := v.Encrypt(&file, ways...)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(text)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !Encrypted(file.Bytes()) || bytes.Contains(file.Bytes(), []byte("whole radio")) {
		t.Fatal("not encrypted")
	}
	read := func(b []byte, keys []*Key, typed string) ([]byte, error) {
		r, err := Decrypt(bytes.NewReader(b), keys, typed)
		if err != nil {
			return nil, err
		}
		return io.ReadAll(r)
	}
	for _, x := range []struct {
		keys  []*Key
		typed string
	}{{v.Keys(), ""}, {nil, code}, {nil, pass}, {nil, string(v.Current().File())}} {
		if got, err := read(file.Bytes(), x.keys, x.typed); err != nil || !bytes.Equal(got, text) {
			t.Fatal(x.typed, err)
		}
	}
	other := open(t, t.TempDir())
	for _, typed := range []string{"", NewCode(), "another password"} {
		if _, err := read(file.Bytes(), other.Keys(), typed); !errors.Is(err, ErrWrong) {
			t.Fatal(typed, err)
		}
	}
	if _, err := read(file.Bytes()[:file.Len()-1000], v.Keys(), ""); err == nil {
		t.Fatal("a cut backup must not pass for a whole one")
	}
	b := bytes.Clone(file.Bytes())
	b[len(b)/2] ^= 1
	if _, err := read(b, v.Keys(), ""); err == nil {
		t.Fatal("a changed backup must not open")
	}
	// The age program alone is enough.
	ids, err := age.ParseIdentities(bytes.NewReader(v.Current().File()))
	if err != nil {
		t.Fatal(err)
	}
	r, err := age.Decrypt(bytes.NewReader(file.Bytes()), ids...)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(r); !bytes.Equal(got, text) {
		t.Fatal("different")
	}
}
