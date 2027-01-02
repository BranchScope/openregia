// Package gifts reads what the services where people give money tell about it. Nothing here moves money: it only knows that some arrived.
package gifts

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Gift is what somebody gave.
type Gift struct {
	Ref      string // how the service calls it: it may tell the same one twice
	Name     string // empty when they want to stay unknown
	Text     string
	Amount   int64 // cents
	Currency string
	Receipt  string // the number that who gave can read, when it is not Ref
	Email    string // for who gets something back
}

// Services are the ones that are understood. "other" is any program that sends a name and an amount.
var Services = []string{"kofi", "stripe", "paypal", "coffee", "other"}

var (
	// ErrForged is a message that did not come from the service.
	ErrForged = errors.New("the signature is not right")
	// ErrUnclear is a message that says nothing about a gift.
	ErrUnclear = errors.New("not understood")
)

// Paypal is where PayPal says whether a message is really its own.
var Paypal = "https://ipnpb.paypal.com/cgi-bin/webscr"

// Read understands a message. Nothing and no error: it is about something else. secret is what the service gives to recognize it,
// and may be missing.
func Read(ctx context.Context, service, secret string, h http.Header, body []byte, web *http.Client) (*Gift, error) {
	switch service {
	case "kofi":
		return kofi(secret, body)
	case "stripe":
		return stripe(secret, h.Get("Stripe-Signature"), body, time.Now())
	case "coffee":
		return coffee(secret, h.Get("X-Signature-Sha256"), body)
	case "paypal":
		return paypal(ctx, body, web)
	case "other":
		return other(h.Get("Content-Type"), body)
	}
	return nil, ErrUnclear
}

func sign(secret string, b []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// Money reads an amount as people and programs write it: 5, "5.00", "1,234.50", "5,50".
func Money(v any) (int64, error) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || x < 0 || x > 1e9 {
			return 0, ErrUnclear
		}
		return int64(math.Round(x * 100)), nil
	case json.Number:
		return Money(string(x))
	case string:
		x = strings.TrimSpace(x)
		if i := strings.LastIndexAny(x, ".,"); i >= 0 && len(x)-i-1 != 3 { // that one is before the cents, the others are among the thousands
			x = strings.NewReplacer(".", "", ",", "").Replace(x[:i]) + "." + x[i+1:]
		} else {
			x = strings.NewReplacer(".", "", ",", "").Replace(x)
		}
		f, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return 0, ErrUnclear
		}
		return Money(f)
	}
	return 0, ErrUnclear
}

func whole(g *Gift) (*Gift, error) {
	g.Currency = strings.ToUpper(strings.TrimSpace(g.Currency))
	if g.Amount <= 0 || len(g.Currency) != 3 || strings.Trim(g.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return nil, ErrUnclear
	}
	return g, nil
}

// https://ko-fi.com/manage/webhooks
func kofi(secret string, body []byte) (*Gift, error) {
	f, err := url.ParseQuery(string(body))
	if err != nil {
		return nil, ErrUnclear
	}
	var m struct {
		Token    string `json:"verification_token"`
		ID       string `json:"message_id"`
		Public   *bool  `json:"is_public"`
		Name     string `json:"from_name"`
		Message  string `json:"message"`
		Amount   string `json:"amount"`
		Currency string `json:"currency"`
		Email    string `json:"email"`
		Receipt  string `json:"kofi_transaction_id"`
	}
	if json.Unmarshal([]byte(f.Get("data")), &m) != nil || m.ID == "" {
		return nil, ErrUnclear
	}
	if secret != "" && !same(secret, m.Token) {
		return nil, ErrForged
	}
	g := &Gift{Ref: m.ID, Name: m.Name, Text: m.Message, Currency: m.Currency, Email: m.Email, Receipt: m.Receipt}
	if m.Public != nil && !*m.Public {
		g.Name, g.Text = "", ""
	}
	if g.Amount, err = Money(m.Amount); err != nil {
		return nil, err
	}
	return whole(g)
}

// These are written without cents: https://docs.stripe.com/currencies#zero-decimal
var round = []string{"BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"}

// https://docs.stripe.com/webhooks#verify-manually
func stripe(secret, signature string, body []byte, now time.Time) (*Gift, error) {
	if secret != "" {
		var at string
		good := false
		for part := range strings.SplitSeq(signature, ",") {
			switch k, v, _ := strings.Cut(strings.TrimSpace(part), "="); k {
			case "t":
				at = v
			case "v1":
				good = good || same(v, sign(secret, append([]byte(at+"."), body...)))
			}
		}
		n, _ := strconv.ParseInt(at, 10, 64)
		if d := now.Sub(time.Unix(n, 0)); !good || d > 10*time.Minute || d < -10*time.Minute {
			return nil, ErrForged
		}
	}
	var m struct {
		Type string `json:"type"`
		Live *bool  `json:"livemode"`
		Data struct {
			Object struct {
				ID       string `json:"id"`
				Paid     string `json:"payment_status"`
				Total    int64  `json:"amount_total"`
				Sum      int64  `json:"amount_paid"` // this and those below are of an invoice
				Mail     string `json:"customer_email"`
				Why      string `json:"billing_reason"`
				Currency string `json:"currency"`
				Customer struct {
					Email string `json:"email"`
				} `json:"customer_details"`
				Fields []struct {
					Key  string `json:"key"`
					Text struct {
						Value string `json:"value"`
					} `json:"text"`
				} `json:"custom_fields"`
			} `json:"object"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &m) != nil || m.Type == "" {
		return nil, ErrUnclear
	}
	o := m.Data.Object
	if m.Type == "invoice.paid" && o.Why == "subscription_cycle" && o.Sum > 0 { // the next payments: the first one is a checkout like the others
		o.Paid, o.Total, o.Customer.Email = "paid", o.Sum, o.Mail
	} else if m.Type != "checkout.session.completed" && m.Type != "checkout.session.async_payment_succeeded" || o.Paid != "paid" {
		return nil, nil
	}
	g := &Gift{Ref: o.ID, Amount: o.Total, Currency: o.Currency, Email: o.Customer.Email} // the name on the card is not for everybody: only the one written in a field of its own
	if slices.Contains(round, strings.ToUpper(g.Currency)) {
		g.Amount *= 100
	}
	for _, f := range o.Fields {
		switch k := strings.ToLower(f.Key); {
		case strings.Contains(k, "name") || strings.Contains(k, "nome"):
			g.Name = f.Text.Value
		case strings.Contains(k, "mess"):
			g.Text = f.Text.Value
		}
	}
	return whole(g)
}

// https://help.buymeacoffee.com/en/articles/7950646-webhooks
func coffee(secret, signature string, body []byte) (*Gift, error) {
	if secret != "" && !same(strings.ToLower(strings.TrimPrefix(signature, "sha256=")), sign(secret, body)) {
		return nil, ErrForged
	}
	var m struct {
		Type string `json:"type"`
		Data struct {
			ID       json.Number `json:"id"`
			Ref      string      `json:"transaction_id"`
			Amount   any         `json:"amount"`
			Currency string      `json:"currency"`
			Name     string      `json:"supporter_name"`
			Note     string      `json:"support_note"`
			Hidden   any         `json:"note_hidden"`
			Email    string      `json:"supporter_email"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &m) != nil || m.Type == "" {
		return nil, ErrUnclear
	}
	if !slices.Contains([]string{"donation.created", "extra_purchase.created", "membership.started", "recurring_donation.started"}, m.Type) {
		return nil, nil
	}
	g := &Gift{Ref: m.Data.Ref, Name: m.Data.Name, Text: m.Data.Note, Currency: m.Data.Currency, Email: m.Data.Email}
	if g.Ref == "" {
		g.Ref = m.Type + " " + m.Data.ID.String()
	}
	if m.Data.Hidden == true || m.Data.Hidden == "true" {
		g.Text = ""
	}
	if n := strings.ToLower(g.Name); n == "someone" || n == "anonymous" {
		g.Name = ""
	}
	var err error
	if g.Amount, err = Money(m.Data.Amount); err != nil {
		return nil, err
	}
	return whole(g)
}

// https://developer.paypal.com/api/nvp-soap/ipn/IPNImplementation/
func paypal(ctx context.Context, body []byte, web *http.Client) (*Gift, error) {
	f, err := url.ParseQuery(string(body))
	if err != nil || f.Get("txn_id") == "" {
		return nil, ErrUnclear
	}
	if f.Get("payment_status") != "Completed" || f.Get("test_ipn") == "1" {
		return nil, nil
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, Paypal, bytes.NewReader(append([]byte("cmd=_notify-validate&"), body...)))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("User-Agent", "OpenRegia")
	res, err := web.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if b, _ := io.ReadAll(io.LimitReader(res.Body, 100)); strings.TrimSpace(string(b)) != "VERIFIED" {
		if res.StatusCode != http.StatusOK {
			return nil, errors.New("PayPal does not answer: " + res.Status) // it tries again by itself
		}
		return nil, ErrForged
	}
	g := &Gift{Ref: f.Get("txn_id"), Name: f.Get("first_name"), Text: f.Get("memo"), Currency: f.Get("mc_currency"), Email: f.Get("payer_email")} // never the surname
	if g.Amount, err = Money(f.Get("mc_gross")); err != nil {
		return nil, err
	}
	return whole(g)
}

func other(kind string, body []byte) (*Gift, error) {
	m := map[string]any{}
	if strings.HasPrefix(kind, "application/x-www-form-urlencoded") {
		f, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, ErrUnclear
		}
		for k := range f {
			m[k] = f.Get(k)
		}
	} else if json.Unmarshal(body, &m) != nil {
		return nil, ErrUnclear
	}
	text := func(k string) string { s, _ := m[k].(string); return s }
	g := &Gift{Ref: text("id"), Name: text("name"), Text: text("message"), Currency: text("currency"), Email: text("email")}
	var err error
	if g.Amount, err = Money(m["amount"]); err != nil {
		return nil, err
	}
	return whole(g)
}
