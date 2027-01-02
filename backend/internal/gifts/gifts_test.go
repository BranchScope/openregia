package gifts

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func read(t *testing.T, service, secret string, h map[string]string, body string) (*Gift, error) {
	t.Helper()
	x := http.Header{}
	for k, v := range h {
		x.Set(k, v)
	}
	return Read(t.Context(), service, secret, x, []byte(body), http.DefaultClient)
}

func TestServices(t *testing.T) {
	paypal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if s := string(b); strings.HasPrefix(s, "cmd=_notify-validate&") && strings.Contains(s, "txn_id=61E") {
			_, _ = io.WriteString(w, "VERIFIED")
			return
		}
		_, _ = io.WriteString(w, "INVALID")
	}))
	defer paypal.Close()
	Paypal = paypal.URL

	kofi := func(more string) string {
		return "data=" + url.QueryEscape(`{"verification_token":"tok","message_id":"k-1","timestamp":"2026-12-31T10:00:00Z","type":"Donation","is_public":true,"from_name":"Jo Example","message":"Good luck!","amount":"3.00","url":"x","email":"jo@example.com","currency":"USD"`+more+`}`)
	}
	card := `{"type":"checkout.session.completed","livemode":true,"data":{"object":{"id":"cs_1","payment_status":"paid","amount_total":1250,"currency":"eur","customer_details":{"name":"MARIO ROSSI"},"custom_fields":[{"key":"yourname","text":{"value":"Mario"}},{"key":"message","text":{"value":"ciao"}}]}}}`
	at := strconv.FormatInt(time.Now().Unix(), 10)
	good := map[string]string{"Stripe-Signature": "t=" + at + ",v1=00,v1=" + sign("whsec", []byte(at+"."+card))}
	old := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	bmc := `{"type":"donation.created","live_mode":true,"event_id":1,"data":{"id":58,"amount":5,"currency":"USD","note_hidden":"true","support_note":"secret","supporter_name":"John","transaction_id":"pi_3"}}`
	for _, x := range []struct {
		name, service, secret string
		h                     map[string]string
		body                  string
		want                  *Gift
		err                   error
	}{
		{"ko-fi", "kofi", "tok", nil, kofi(""), &Gift{"k-1", "Jo Example", "Good luck!", 300, "USD", "", "jo@example.com"}, nil},
		{"ko-fi without a secret", "kofi", "", nil, kofi(""), &Gift{"k-1", "Jo Example", "Good luck!", 300, "USD", "", "jo@example.com"}, nil},
		{"ko-fi, private", "kofi", "tok", nil, kofi(`,"is_public":false`), &Gift{"k-1", "", "", 300, "USD", "", "jo@example.com"}, nil},
		{"ko-fi, not from it", "kofi", "other", nil, kofi(""), nil, ErrForged},
		{"stripe", "stripe", "whsec", good, card, &Gift{"cs_1", "Mario", "ciao", 1250, "EUR", "", ""}, nil},
		{"stripe, changed on the way", "stripe", "whsec", good, strings.Replace(card, "1250", "9950", 1), nil, ErrForged},
		{"stripe, sent again later", "stripe", "whsec", map[string]string{"Stripe-Signature": "t=" + old + ",v1=" + sign("whsec", []byte(old+"."+card))}, card, nil, ErrForged},
		{"stripe, no signature", "stripe", "whsec", nil, card, nil, ErrForged},
		{"stripe, yen", "stripe", "", nil, strings.Replace(card, "eur", "jpy", 1), &Gift{"cs_1", "Mario", "ciao", 125000, "JPY", "", ""}, nil},
		{"stripe, not paid yet", "stripe", "", nil, strings.Replace(card, `"paid"`, `"unpaid"`, 1), nil, nil},
		{"stripe, the second month", "stripe", "", nil, `{"type":"invoice.paid","livemode":true,"data":{"object":{"id":"in_2","amount_paid":500,"currency":"eur","customer_email":"mario@example.com","customer_name":"MARIO ROSSI","billing_reason":"subscription_cycle"}}}`, &Gift{"in_2", "", "", 500, "EUR", "", "mario@example.com"}, nil},
		{"stripe, the first month has come as a checkout", "stripe", "", nil, `{"type":"invoice.paid","livemode":true,"data":{"object":{"id":"in_1","amount_paid":500,"currency":"eur","billing_reason":"subscription_create"}}}`, nil, nil},
		{"stripe, a month for free", "stripe", "", nil, `{"type":"invoice.paid","livemode":true,"data":{"object":{"id":"in_3","amount_paid":0,"currency":"eur","billing_reason":"subscription_cycle"}}}`, nil, nil},
		{"stripe, something else", "stripe", "", nil, `{"type":"customer.created","data":{"object":{"id":"x"}}}`, nil, nil},
		{"coffee", "coffee", "s", map[string]string{"x-signature-sha256": sign("s", []byte(bmc))}, bmc, &Gift{"pi_3", "John", "", 500, "USD", "", ""}, nil},
		{"coffee, not from it", "coffee", "s", map[string]string{"x-signature-sha256": sign("z", []byte(bmc))}, bmc, nil, ErrForged},
		{"coffee, refunded", "coffee", "", nil, strings.Replace(bmc, "created", "refunded", 1), nil, nil},
		{"paypal", "paypal", "", nil, "txn_id=61E&payment_status=Completed&mc_gross=19.95&mc_currency=EUR&first_name=Test&last_name=User&memo=for+you", &Gift{"61E", "Test", "for you", 1995, "EUR", "", ""}, nil},
		{"paypal, not from it", "paypal", "", nil, "txn_id=99Z&payment_status=Completed&mc_gross=19.95&mc_currency=EUR", nil, ErrForged},
		{"paypal, waiting", "paypal", "", nil, "txn_id=61E&payment_status=Pending&mc_gross=19.95&mc_currency=EUR", nil, nil},
		{"other", "other", "", nil, `{"name":"Ann","amount":"5,50","currency":"eur","message":"hi","id":"7"}`, &Gift{"7", "Ann", "hi", 550, "EUR", "", ""}, nil},
		{"other, a form", "other", "", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "name=Ann&amount=5&currency=EUR", &Gift{"", "Ann", "", 500, "EUR", "", ""}, nil},
		{"other, less than nothing", "other", "", nil, `{"amount":-5,"currency":"EUR"}`, nil, ErrUnclear},
		{"other, no currency", "other", "", nil, `{"amount":5}`, nil, ErrUnclear},
		{"nonsense", "kofi", "", nil, "%%%", nil, ErrUnclear}, {"nonsense", "stripe", "", nil, "[]", nil, ErrUnclear}, {"nonsense", "coffee", "", nil, "", nil, ErrUnclear}, {"nonsense", "paypal", "", nil, "a=b", nil, ErrUnclear}, {"nobody knows it", "x", "", nil, "", nil, ErrUnclear},
	} {
		g, err := read(t, x.service, x.secret, x.h, x.body)
		if !errors.Is(err, x.err) || (g == nil) != (x.want == nil) || g != nil && *g != *x.want {
			t.Errorf("%s: %+v %v", x.name, g, err)
		}
	}
}

func TestMoney(t *testing.T) {
	for in, want := range map[string]int64{"5": 500, "5.5": 550, "5,50": 550, "1,234.50": 123450, "1.234,50": 123450, "1,234": 123400, " 12.00 ": 1200} {
		if v, err := Money(in); err != nil || v != want {
			t.Errorf("%q: %d %v", in, v, err)
		}
	}
	for _, in := range []any{"", "x", "-3", "NaN", "1e99", nil, true} {
		if v, err := Money(in); err == nil {
			t.Errorf("%v: %d", in, v)
		}
	}
}
