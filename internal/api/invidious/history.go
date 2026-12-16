package invidious

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"directfin/internal/invidiousaccount"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// HistoryBackend rechecks account revision, key digest and current library
// permissions inside the storage transaction. No user identity comes from HTTP.
type HistoryBackend interface {
	History(ctx context.Context, subject GrantSubject, op, videoID string, localEnabled bool, view string) ([]string, int)
}

const historyCookieAAD = "directfin-invidious-history-session-v1\x00"
const historyCookieTTL = 30 * 24 * time.Hour
const accountRequestLimit = 4

var historyID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

type historySession struct {
	Subject GrantSubject
	Expires int64
}

// EnableHistory is startup-only, and never admits the shared preview key.
func (a *Adapter) EnableHistory(b HistoryBackend, allowInsecureHTTP ...bool) error {
	if b == nil || a.auth == nil || a.grants == nil || a.public == nil || a.history != nil {
		return errors.New("Invidious history requires multiuser authorization and a configured public origin")
	}
	if a.public.Scheme != "https" {
		if a.public.Scheme != "http" || len(allowInsecureHTTP) != 1 || !allowInsecureHTTP[0] {
			return errors.New("Invidious history requires an HTTPS origin (HTTP testing requires DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP=true)")
		}
		slog.Warn("Invidious history uses insecure HTTP testing mode; credentials and history are not protected in transit")
	}
	a.accountSlots = make(chan struct{}, accountRequestLimit)
	a.history = b
	a.feed = &subscriptionFeed{jobs: make(chan struct{}, 2), workers: make(chan struct{}, 4)}
	return nil
}
func (a *Adapter) sealHistorySession(subject GrantSubject) (string, error) {
	raw, err := json.Marshal(historySession{subject, time.Now().Add(historyCookieTTL).Unix()})
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.grants.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, []byte(historyCookieAAD+a.public.String()))), nil
}
func (a *Adapter) validHistorySession(r *http.Request, subject GrantSubject) bool {
	var token string
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == "SID" {
			count++
			token = c.Value
		}
	}
	if count != 1 || len(token) > 1024 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	n := a.grants.NonceSize()
	if err != nil || len(b) < n+a.grants.Overhead() {
		return false
	}
	raw, err := a.grants.Open(nil, b[:n], b[n:], []byte(historyCookieAAD+a.public.String()))
	if err != nil {
		return false
	}
	var s historySession
	return json.Unmarshal(raw, &s) == nil && s.Expires > time.Now().Unix() && s.Subject.valid() && s.Subject == subject
}
func (a *Adapter) serveHistory(w http.ResponseWriter, r *http.Request, subject GrantSubject) {
	if r.URL.RawPath != "" || strings.Contains(r.URL.EscapedPath(), "%") || len(r.URL.RawQuery) > 1024 {
		fail(w, 400, "invalid account request")
		return
	}
	// Native Videre sends no Origin. Browsers must be same origin; the required
	// custom API key is a second, non-cookie credential on all account requests.
	if origins := r.Header.Values("Origin"); len(origins) > 0 && (len(origins) != 1 || origins[0] != a.public.Scheme+"://"+a.public.Host) {
		fail(w, 403, "access denied")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		fail(w, 400, "invalid account request")
		return
	}
	for _, v := range q {
		if len(v) != 1 {
			fail(w, 400, "invalid account request")
			return
		}
	}
	login := r.URL.Path == "/login"
	if !login && !a.validHistorySession(r, subject) {
		authFailure(w, 401)
		return
	}
	a.serveHistoryOperation(w, r, subject, q, login)
}

// Shared only after the native SID or dedicated browser admission gate.
func (a *Adapter) serveHistoryOperation(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values, login bool) {
	var err error
	// Bound admitted account work, including body parsing, metadata lookups,
	// storage and response encoding. Authentication has its own limiter.
	select {
	case a.accountSlots <- struct{}{}:
		defer func() { <-a.accountSlots }()
	default:
		w.Header().Set("Retry-After", "2")
		fail(w, 429, "account requests busy")
		return
	}
	if login {
		a.historyLogin(w, r, subject, q)
		return
	}
	if r.Method == http.MethodGet && r.ContentLength != 0 {
		fail(w, 400, "unexpected request body")
		return
	}
	path := r.URL.Path
	if backend, ok := a.history.(PlaylistBackend); ok && (path == watchLaterRoot || strings.HasPrefix(path, watchLaterRoot+"/")) {
		a.serveWatchLater(w, r, subject, q, backend)
		return
	}
	if backend, ok := a.history.(PlaylistBackend); ok && (path == privatePlaylistsRoot || strings.HasPrefix(path, privatePlaylistsRoot+"/")) {
		a.servePrivatePlaylists(w, r, subject, q, backend)
		return
	}
	if backend, ok := a.history.(SubscriptionBackend); ok && (path == subscriptionsRoot || strings.HasPrefix(path, subscriptionsRoot+"/")) {
		a.serveSubscriptions(w, r, subject, q, backend)
		return
	}
	if backend, ok := a.history.(SubscriptionBackend); ok && path == "/api/v1/auth/feed" {
		a.serveSubscriptionFeed(w, r, subject, q, backend)
		return
	}
	if path == "/api/v1/auth/subscriptions" && r.Method == http.MethodGet {
		// Videre validates a signed-in account using this list. Subscriptions are
		// not implemented in this increment; no existing server subscriptions exist.
		if !historyQuery(q, false) {
			fail(w, 400, "invalid account request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]\n"))
		return
	}
	const root = "/api/v1/auth/history"
	if strings.HasPrefix(path, root+"/") && strings.HasSuffix(path, "/progress") {
		a.serveHistoryProgress(w, r, subject, q, strings.TrimSuffix(strings.TrimPrefix(path, root+"/"), "/progress"))
		return
	}
	id := ""
	if path != root {
		var ok bool
		id, ok = strings.CutPrefix(path, root+"/")
		if !ok {
			fail(w, 501, "account feature not implemented")
			return
		}
		if !historyID.MatchString(id) {
			fail(w, 400, "invalid video identifier")
			return
		}
	}
	op := ""
	switch {
	case path == root && r.Method == http.MethodGet:
		op = "list"
	case path == root && r.Method == http.MethodDelete:
		op = "clear"
	case id != "" && r.Method == http.MethodPost:
		op = "add"
	case id != "" && r.Method == http.MethodDelete:
		op = "delete"
	default:
		fail(w, 405, "method not allowed")
		return
	}
	view, valid := a.requestHistoryView(r, q, op)
	if !valid || !historyQuery(q, op == "list") {
		fail(w, 400, "invalid account request")
		return
	}
	page, size := 1, 100
	if op == "list" {
		if q.Has("page") {
			page, err = strconv.Atoi(q.Get("page"))
			if err != nil || page < 1 || page > 10000 {
				fail(w, 400, "invalid history page")
				return
			}
		}
		if q.Has("max_results") {
			size, err = strconv.Atoi(q.Get("max_results"))
			if err != nil || size < 1 || size > 200 {
				fail(w, 400, "invalid history size")
				return
			}
		}
	}
	if op != "list" && r.ContentLength != 0 {
		fail(w, 400, "unexpected request body")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	ids, status := a.history.History(ctx, subject, op, id, a.local != nil, view)
	if status != 0 {
		authFailure(w, status)
		return
	}
	if op != "list" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	start := min((page-1)*size, len(ids))
	end := min(start+size, len(ids))
	w.Header().Set("Content-Type", "application/json")
	if ids == nil {
		ids = []string{}
	}
	_ = json.NewEncoder(w).Encode(ids[start:end])
}
func historyQuery(q url.Values, pagination bool) bool {
	for k := range q {
		switch k {
		case "local":
			if q.Get(k) != "true" {
				return false
			}
		case "page", "max_results":
			if !pagination {
				return false
			}
		default:
			return false
		}
	}
	return true
}
func (a *Adapter) historyLogin(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(w, 405, "method not allowed")
		return
	}
	if len(q) != 1 || q.Get("type") != "invidious" {
		fail(w, 400, "invalid login request")
		return
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		fail(w, 400, "invalid login request")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err = r.ParseForm(); err != nil || len(r.PostForm) != 2 || len(r.PostForm["email"]) != 1 || len(r.PostForm["password"]) != 1 {
		fail(w, 400, "invalid login request")
		return
	}
	password := r.PostForm.Get("password")
	hash := sha256.Sum256([]byte(password))
	if r.PostForm.Get("email") != "directfin" || subtle.ConstantTimeCompare(hash[:], subject.Digest[:]) != 1 {
		authFailure(w, 401)
		return
	}
	// A slow login body must not mint a session for a credential revoked
	// after the initial request authorization. Reuse the bounded validator.
	if status := a.authorizeGrant(r, subject); status != 0 {
		authFailure(w, status)
		return
	}
	token, err := a.sealHistorySession(subject)
	if err != nil {
		fail(w, 503, "session unavailable")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "SID", Value: token, Path: "/api/v1/auth/", Secure: a.public.Scheme == "https", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(historyCookieTTL.Seconds())})
	w.Header().Set("Location", "/")
	w.WriteHeader(http.StatusFound)
}

// Videre copies custom headers from the account used for history sync.
// Explicit views are for reading and removal. Writes follow the connection.
func (a *Adapter) requestHistoryView(r *http.Request, q url.Values, op string) (string, bool) {
	view := invidiousaccount.HistoryCombined
	if headers := r.Header.Values(CatalogHeader); len(headers) > 0 {
		if len(headers) != 1 {
			return "", false
		}
		switch headers[0] {
		case "music":
			view = invidiousaccount.HistoryMusic
		case "video":
			view = invidiousaccount.HistoryVideo
		default:
			return "", false
		}
	}
	if values, ok := q["view"]; ok {
		if op == "add" || len(values) != 1 || !invidiousaccount.ValidHistoryView(values[0]) {
			return "", false
		}
		view = values[0]
		q.Del("view")
	}
	return view, true
}
