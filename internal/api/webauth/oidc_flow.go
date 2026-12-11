package webauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	oidcStartPath    = "/browse/auth/oidc/start"
	oidcCallbackPath = "/browse/auth/oidc/callback"
	oidcCookie       = "__Host-directfin-oidc"
	oidcTTL          = 5 * time.Minute
	maxPendingOIDC   = 256
)

var (
	ErrOIDCRejected    = errors.New("OIDC authentication rejected")
	ErrOIDCUnavailable = errors.New("OIDC authentication unavailable")
)

// VerifiedIdentity contains claims from a verified ID token, not an account or
// authorization decision. Only issuer + subject may identify an OIDC account.
type VerifiedIdentity struct {
	Issuer, Subject, Username, Name, Email string
	EmailVerified                          bool
	Groups                                 []string
}

type oidcProvider interface {
	authorizationURL(state, nonce, verifier string) string
	exchange(context.Context, string, string, string) (VerifiedIdentity, error)
}
type oidcAttempt struct {
	binding, nonce, verifier string
	expires                  time.Time
}

// OIDCFlow is deliberately not wired into server startup. Callback consumes a
// browser-bound transaction and returns verified claims to a future provisioning
// layer; it never issues a Directfin session or links an account itself.
type OIDCFlow struct {
	origin    string
	issuer    string
	provider  oidcProvider
	mu        sync.Mutex
	pending   map[string]oidcAttempt
	exchanges chan struct{}
	now       func() time.Time
}

func newOIDCFlow(origin, issuer string, provider oidcProvider) *OIDCFlow {
	return &OIDCFlow{origin: origin, issuer: issuer, provider: provider, pending: make(map[string]oidcAttempt), exchanges: make(chan struct{}, 4), now: time.Now}
}

func randomOIDCValue() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func validOIDCValue(s string) bool {
	if len(s) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == 32
}
func sameOIDCValue(a, b string) bool {
	return validOIDCValue(a) && validOIDCValue(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
func (f *OIDCFlow) prune(now time.Time) {
	for state, a := range f.pending {
		if !now.Before(a.expires) {
			delete(f.pending, state)
		}
	}
}
func (f *OIDCFlow) begin(previous string) (string, oidcAttempt, error) {
	var a oidcAttempt
	state, err := randomOIDCValue()
	if err != nil {
		return "", a, err
	}
	if a.binding, err = randomOIDCValue(); err != nil {
		return "", a, err
	}
	if a.nonce, err = randomOIDCValue(); err != nil {
		return "", a, err
	}
	if a.verifier, err = randomOIDCValue(); err != nil {
		return "", a, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	f.prune(now)
	// Starting over in the same browser invalidates its previous transaction.
	for k, v := range f.pending {
		if sameOIDCValue(previous, v.binding) {
			delete(f.pending, k)
		}
	}
	if len(f.pending) >= maxPendingOIDC {
		return "", oidcAttempt{}, ErrOIDCUnavailable
	}
	a.expires = now.Add(oidcTTL)
	f.pending[state] = a
	return state, a, nil
}
func (f *OIDCFlow) consume(state, binding string) (oidcAttempt, bool) {
	if !validOIDCValue(state) || !validOIDCValue(binding) {
		return oidcAttempt{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prune(f.now())
	a, ok := f.pending[state]
	if !ok || !sameOIDCValue(binding, a.binding) {
		return oidcAttempt{}, false
	}
	delete(f.pending, state)
	return a, true
}
func oidcHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
}

// Start requires the existing local-form CSRF cookie and exact HTTPS Origin.
// The verifier and nonce stay server-side; only a random binding is in the cookie.
func (f *OIDCFlow) Start(w http.ResponseWriter, r *http.Request) {
	oidcHeaders(w)
	if r.URL.Path != oidcStartPath {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	h := Handler{origin: f.origin}
	if !h.form(w, r) {
		return
	}
	state, a, err := f.begin(h.readCookie(r, oidcCookie))
	if err != nil {
		http.Error(w, "OIDC authentication unavailable", 503)
		return
	}
	h.cookie(w, oidcCookie, a.binding, oidcTTL)
	http.Redirect(w, r, f.provider.authorizationURL(state, a.nonce, a.verifier), http.StatusSeeOther)
}

// Callback requires a unique state, authorization code and browser binding. A
// matching transaction is consumed before any token exchange, even on failure.
// Do not log callback URLs, tokens, codes, claims or provider error descriptions.
func (f *OIDCFlow) Callback(w http.ResponseWriter, r *http.Request) (VerifiedIdentity, error) {
	oidcHeaders(w)
	if r.URL.Path != oidcCallbackPath || r.Method != http.MethodGet || len(r.URL.RawQuery) > 16384 {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	states := q["state"]
	if len(states) != 1 {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	h := Handler{origin: f.origin}
	a, ok := f.consume(states[0], h.readCookie(r, oidcCookie))
	if !ok {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	h.clearCookie(w, oidcCookie)
	if issuers, present := q["iss"]; present && (len(issuers) != 1 || issuers[0] != f.issuer) {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	codes := q["code"]
	if len(q["error"]) != 0 || len(codes) != 1 || codes[0] == "" || len(codes[0]) > 8192 {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	// Bound simultaneous upstream exchanges; failed or busy attempts cannot be replayed.
	select {
	case f.exchanges <- struct{}{}:
		defer func() { <-f.exchanges }()
	default:
		return VerifiedIdentity{}, ErrOIDCUnavailable
	}
	// Provider implementation validates the signed ID token, issuer, audience and nonce.
	return f.provider.exchange(r.Context(), codes[0], a.verifier, a.nonce)
}
