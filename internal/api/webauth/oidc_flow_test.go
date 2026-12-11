package webauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeOIDCProvider struct {
	exchanges atomic.Int32
	err       error
}

func (p *fakeOIDCProvider) authorizationURL(state, nonce, verifier string) string {
	return "https://idp.example.test/auth?" + url.Values{"state": {state}, "nonce": {nonce}}.Encode()
}
func (p *fakeOIDCProvider) exchange(_ context.Context, code, verifier, nonce string) (VerifiedIdentity, error) {
	p.exchanges.Add(1)
	if code != "good" || !validOIDCValue(verifier) || !validOIDCValue(nonce) {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	if p.err != nil {
		return VerifiedIdentity{}, p.err
	}
	return VerifiedIdentity{Issuer: "https://idp.example.test", Subject: "opaque-subject", Username: "alice"}, nil
}

func TestOIDCFlow(t *testing.T) {
	const origin = "https://directfin.example.test"
	p := &fakeOIDCProvider{}
	f := newOIDCFlow(origin, "https://idp.example.test", p)
	now := time.Now()
	f.now = func() time.Time { return now }
	nonce := strings.Repeat("a", 64)
	start := func(method, requestOrigin, formNonce string, previous *http.Cookie, want int) (string, *http.Cookie) {
		t.Helper()
		r := httptest.NewRequest(method, origin+oidcStartPath, strings.NewReader(url.Values{"csrf": {formNonce}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", requestOrigin)
		r.AddCookie(&http.Cookie{Name: csrfCookie, Value: nonce})
		if previous != nil {
			r.AddCookie(previous)
		}
		w := httptest.NewRecorder()
		f.Start(w, r)
		if w.Code != want {
			t.Fatalf("start status %d, want %d", w.Code, want)
		}
		if want != 303 {
			return "", nil
		}
		loc, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if loc.Host != "idp.example.test" || !validOIDCValue(loc.Query().Get("state")) || !validOIDCValue(loc.Query().Get("nonce")) {
			t.Fatal("invalid redirect")
		}
		cs := w.Result().Cookies()
		if len(cs) != 1 || cs[0].Name != oidcCookie || !cs[0].Secure || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteLaxMode || cs[0].Path != "/" || cs[0].Domain != "" || cs[0].MaxAge != 300 {
			t.Fatal("unsafe transaction cookie")
		}
		return loc.Query().Get("state"), cs[0]
	}
	callback := func(method, query string, cookies ...*http.Cookie) (VerifiedIdentity, error, *httptest.ResponseRecorder) {
		r := httptest.NewRequest(method, origin+oidcCallbackPath+"?"+query, nil)
		for _, c := range cookies {
			if c != nil {
				r.AddCookie(c)
			}
		}
		w := httptest.NewRecorder()
		id, err := f.Callback(w, r)
		return id, err, w
	}
	start("GET", origin, nonce, nil, 405)
	start("POST", "https://evil.test", nonce, nil, 403)
	start("POST", origin, "bad", nil, 403)
	state, c := start("POST", origin, nonce, nil, 303)
	query := "state=" + state + "&code=good"
	for _, tc := range []struct {
		method, q string
		cookies   []*http.Cookie
	}{
		{"POST", query, []*http.Cookie{c}},
		{"GET", query, nil},
		{"GET", query, []*http.Cookie{c, c}},
		{"GET", "state=" + strings.Repeat("a", 43) + "&code=good", []*http.Cookie{c}},
		{"GET", query + "&state=" + state, []*http.Cookie{c}},
	} {
		if _, err, _ := callback(tc.method, tc.q, tc.cookies...); !errors.Is(err, ErrOIDCRejected) {
			t.Fatal("invalid transaction accepted")
		}
	}
	if p.exchanges.Load() != 0 {
		t.Fatal("invalid request reached provider")
	}
	id, err, w := callback("GET", query, c)
	if err != nil || id.Subject != "opaque-subject" {
		t.Fatal("callback failed", err)
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != oidcCookie || cs[0].MaxAge >= 0 {
		t.Fatal("cookie not cleared or session created")
	}
	if _, err, _ := callback("GET", query, c); !errors.Is(err, ErrOIDCRejected) {
		t.Fatal("replay accepted")
	}
	// Starting a new flow replaces the old browser transaction.
	old, oldCookie := start("POST", origin, nonce, nil, 303)
	fresh, freshCookie := start("POST", origin, nonce, oldCookie, 303)
	if _, err, _ := callback("GET", "state="+old+"&code=good", oldCookie); err == nil {
		t.Fatal("replaced attempt accepted")
	}
	// Provider errors consume a matching transaction too.
	if _, err, _ := callback("GET", "state="+fresh+"&error=access_denied", freshCookie); err == nil {
		t.Fatal("provider denial accepted")
	}
	if _, err, _ := callback("GET", "state="+fresh+"&code=good", freshCookie); err == nil {
		t.Fatal("denied attempt replayed")
	}
	expired, ec := start("POST", origin, nonce, nil, 303)
	now = now.Add(oidcTTL)
	if _, err, _ := callback("GET", "state="+expired+"&code=good", ec); err == nil {
		t.Fatal("expired attempt accepted")
	}
	// An authorization response that names a different issuer is rejected
	// before contacting the token endpoint, and cannot be replayed.
	wrongIssuer, wc := start("POST", origin, nonce, nil, 303)
	beforeIssuer := p.exchanges.Load()
	if _, err, _ := callback("GET", "state="+wrongIssuer+"&code=good&iss=https%3A%2F%2Fother.test", wc); err == nil || p.exchanges.Load() != beforeIssuer {
		t.Fatal("issuer mix-up accepted")
	}
	if _, err, _ := callback("GET", "state="+wrongIssuer+"&code=good", wc); err == nil {
		t.Fatal("issuer mismatch replayed")
	}
	// Concurrent callbacks can consume a transaction only once.
	state, c = start("POST", origin, nonce, nil, 303)
	before := p.exchanges.Load()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); callback("GET", "state="+state+"&code=good", c) }()
	}
	wg.Wait()
	if p.exchanges.Load() != before+1 {
		t.Fatal("transaction consumed multiple times")
	}
	// Exchange failures also consume state.
	state, c = start("POST", origin, nonce, nil, 303)
	p.err = ErrOIDCUnavailable
	if _, err, _ := callback("GET", "state="+state+"&code=good", c); !errors.Is(err, ErrOIDCUnavailable) {
		t.Fatal("exchange failure not returned")
	}
	if _, err, _ := callback("GET", "state="+state+"&code=good", c); !errors.Is(err, ErrOIDCRejected) {
		t.Fatal("failed exchange replayed")
	}
}

func TestOIDCPendingLimit(t *testing.T) {
	f := newOIDCFlow("https://directfin.example.test", "https://idp.example.test", &fakeOIDCProvider{})
	now := time.Now()
	f.now = func() time.Time { return now }
	for i := 0; i < maxPendingOIDC; i++ {
		if _, _, err := f.begin(""); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.begin(""); !errors.Is(err, ErrOIDCUnavailable) {
		t.Fatal("capacity not enforced")
	}
	now = now.Add(oidcTTL)
	if _, _, err := f.begin(""); err != nil || len(f.pending) != 1 {
		t.Fatal("expired transactions not pruned")
	}
}
