package core

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

func TestAlexaCertURL(t *testing.T) {
	for s, want := range map[string]string{
		"https://s3.amazonaws.com/echo.api/echo-api-cert.pem":                  "https://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"HTTPS://S3.AmazonAWS.com:443/echo.api/echo-api-cert.pem":              "https://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/echo.api/../echo.api//echo-api-cert.pem#top": "https://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"http://s3.amazonaws.com/echo.api/echo-api-cert.pem":                   "",
		"https://notamazon.com/echo.api/echo-api-cert.pem":                     "",
		"https://s3.amazonaws.com/EcHo.aPi/echo-api-cert.pem":                  "",
		"https://s3.amazonaws.com/invalid.path/echo-api-cert.pem":              "",
		"https://s3.amazonaws.com:563/echo.api/echo-api-cert.pem":              "",
		"https://s3.amazonaws.com/echo.api/../bucket-of-somebody/cert.pem":     "",
		"https://s3.amazonaws.com/echo.api/%2e%2e/bucket-of-somebody/cert.pem": "",
		"https://s3.amazonaws.com@example.com/echo.api/echo-api-cert.pem":      "",
		"https://somebody@s3.amazonaws.com/echo.api/echo-api-cert.pem":         "",
		"https://s3.amazonaws.com.example.com/echo.api/echo-api-cert.pem":      "",
		"": "",
	} {
		got, err := alexaCertURL(s)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", s, got, err)
		}
	}
}

// authority signs certificates for the tests.
type authority struct {
	cert *x509.Certificate
	key  *rsa.PrivateKey
}

func (a *authority) sign(t *testing.T, x *x509.Certificate) (*authority, []byte) {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	from, with := x, k
	if a != nil {
		from, with = a.cert, a.key
	}
	x.SerialNumber = big.NewInt(time.Now().UnixNano())
	b, err := x509.CreateCertificate(rand.Reader, x, from, &k.PublicKey, with)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(b)
	return &authority{c, k}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b})
}

func TestAlexaKey(t *testing.T) {
	now := time.Now()
	boss := func(name string) *x509.Certificate {
		return &x509.Certificate{Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-48 * time.Hour), NotAfter: now.Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	}
	leaf := func(name string, from, to time.Duration) *x509.Certificate {
		return &x509.Certificate{Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, NotBefore: now.Add(from), NotAfter: now.Add(to), KeyUsage: x509.KeyUsageDigitalSignature}
	}
	root, rootPEM := (*authority)(nil).sign(t, boss("Root"))
	middle, middlePEM := root.sign(t, boss("Middle"))
	other, _ := (*authority)(nil).sign(t, boss("Somebody else"))
	good, goodPEM := middle.sign(t, leaf(alexaCert, -time.Hour, 24*time.Hour))
	_, oldPEM := middle.sign(t, leaf(alexaCert, -24*time.Hour, -time.Hour))
	_, soonPEM := middle.sign(t, leaf(alexaCert, time.Hour, 24*time.Hour))
	_, namePEM := middle.sign(t, leaf("www.example.com", -time.Hour, 24*time.Hour))
	_, fakePEM := other.sign(t, leaf(alexaCert, -time.Hour, 24*time.Hour))
	roots := x509.NewCertPool()
	roots.AddCert(root.cert)
	for _, x := range []struct {
		name  string
		chain []byte
		ok    bool
	}{
		{"the good one", slices.Concat(goodPEM, middlePEM), true}, {"with the root too", slices.Concat(goodPEM, middlePEM, rootPEM), true}, {"without the one in between", goodPEM, false},
		{"expired", slices.Concat(oldPEM, middlePEM), false}, {"not valid yet", slices.Concat(soonPEM, middlePEM), false}, {"of another site", slices.Concat(namePEM, middlePEM), false},
		{"of somebody else", slices.Concat(fakePEM, middlePEM), false}, {"nothing", nil, false}, {"not a certificate", []byte("<html>"), false},
	} {
		k, _, err := alexaKey(x.chain, roots, now)
		if (err == nil) != x.ok || x.ok && !k.Equal(&good.key.PublicKey) {
			t.Errorf("%s: %v", x.name, err)
		}
	}

	body := []byte(`{"request":{}}`)
	sum := sha256.Sum256(body)
	sig, _ := rsa.SignPKCS1v15(rand.Reader, good.key, crypto.SHA256, sum[:])
	s := base64.StdEncoding.EncodeToString(sig)
	if err := alexaSigned(&good.key.PublicKey, body, s); err != nil {
		t.Error("a good signature is refused:", err)
	}
	if alexaSigned(&good.key.PublicKey, append(body, ' '), s) == nil || alexaSigned(&other.key.PublicKey, body, s) == nil || alexaSigned(&good.key.PublicKey, body, "") == nil || alexaSigned(&good.key.PublicKey, body, "%%") == nil {
		t.Error("a wrong signature is accepted")
	}
}

func TestAlexaName(t *testing.T) {
	for _, x := range []struct {
		name, lang string
		ok         bool
	}{
		{"radio example", "it", true}, {"radio città futura", "it", true}, {"la radio", "it", false}, {"la radio di bari", "it", true}, {"radio", "it", false}, {"radio 105", "it", false},
		{"apri radio example", "it", false}, {"alexa radio", "it", false}, {"radio skill", "en", false}, {"the station", "en", false}, {"joe's radio", "en", true}, {"u. c. m. radio", "en", true},
		{"rock and roll", "en", false}, {"radio @home", "en", false}, {"play music now", "en", false}, {"radio münchen", "de", true}, {"der sender", "de", false}, {"ラジオ 東京", "ja", true}, {"radio tokyo", "ja", false}, {"アレクサラジオ", "ja", false},
		{strings.Repeat("radio ", 9) + "radio", "en", false}, {"", "en", false}, {"радио волна", "en", true},
	} {
		if err := AlexaName(x.name, x.lang); (err == nil) != x.ok {
			t.Errorf("%q in %s: %v", x.name, x.lang, err)
		}
	}
	for s, want := range map[string]string{"Radio Example": "radio example", "RADIO  Città-Futura!": "radio città futura", "Kiss": "radio kiss", "Radio 105": "", "Joe’s Radio": "joe's radio", "": ""} {
		if got := AlexaGuess(s, "it"); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
}

// What people can say follows the rules of Amazon: letters only, and the same sentence never means two things.
func TestAlexaModel(t *testing.T) {
	for _, l := range AlexaLanguages() {
		var m struct {
			InteractionModel struct {
				LanguageModel struct {
					InvocationName string
					Intents        []struct {
						Name    string
						Samples []string
					}
				}
			}
		}
		b, _ := json.Marshal(alexaModel("radio example", l))
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		seen, names, said := map[string]bool{}, []string{}, []string{}
		for _, i := range m.InteractionModel.LanguageModel.Intents {
			names = append(names, i.Name)
			if !strings.HasPrefix(i.Name, "AMAZON.") && len(i.Samples) < 3 {
				t.Errorf("%s: %s has too few sentences", l, i.Name)
			}
			for _, s := range i.Samples {
				if seen[s] {
					t.Errorf("%s: %q twice", l, s)
				}
				seen[s] = true
				said = append(said, s)
				if strings.IndexFunc(s, func(r rune) bool {
					return !unicode.In(r, unicode.L, unicode.M) && !strings.ContainsRune(" '-ー", r)
				}) >= 0 || s != strings.ToLower(s) {
					t.Errorf("%s: %q has something Amazon does not want", l, s)
				}
			}
		}
		for _, n := range []string{"AMAZON.PauseIntent", "AMAZON.ResumeIntent", "AMAZON.StopIntent", "AMAZON.CancelIntent", "AMAZON.HelpIntent"} {
			if !slices.Contains(names, n) {
				t.Errorf("%s: %s is missing", l, n)
			}
		}
		if len(alexaLocales[l]) == 0 || len(alexaSpeech[l].examples) != 3 {
			t.Errorf("%s: no countries, or no examples", l)
		}
		for _, x := range alexaSpeech[l].examples[1:] { // they have to end with one of the sentences
			if !slices.ContainsFunc(said, func(s string) bool { return strings.HasSuffix(x, s) }) {
				t.Errorf("%s: %q is not one of the sentences", l, x)
			}
		}
	}
}

// Whoever asks and hangs up must not leave an error to the next one, and the next one finds the certificate ready.
func TestAlexaSigner(t *testing.T) {
	now := time.Now()
	root, rootPEM := (*authority)(nil).sign(t, &x509.Certificate{Subject: pkix.Name{CommonName: "Root"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign})
	good, goodPEM := root.sign(t, &x509.Certificate{DNSNames: []string{alexaCert}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)})
	fetched := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/root.pem" {
			_, _ = w.Write(rootPEM)
			return
		}
		fetched++
		_, _ = w.Write(goodPEM)
	}))
	defer srv.Close()
	a := Bare(Config{AlexaCerts: srv.URL})
	a.HTTP = srv.Client()
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	for _, ctx := range []context.Context{gone, t.Context()} {
		if k, err := a.alexaSigner(ctx, "https://s3.amazonaws.com/echo.api/cert.pem", func() bool { return true }); err != nil || !k.Equal(&good.key.PublicKey) {
			t.Error(err)
		}
	}
	if fetched != 1 {
		t.Errorf("fetched %d times", fetched)
	}
}
