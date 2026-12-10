package subsonic

import (
	"context"
	"directfin/internal/auth"
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type musicAuthenticator interface {
	AuthenticateMusic(context.Context, url.Values) (identity.Principal, error)
}

// Auth preview intentionally exposes only system/account endpoints. No legacy
// adapter fallback, library, streaming, writes or upstream requests are reachable.
type multiuserAuthPreview struct {
	credentials musicAuthenticator
	origin      string
	slots       chan struct{}
	failures    auth.Limiter
}

func NewMultiuserAuthPreview(c *identity.SubsonicCredentials, origin string) (http.Handler, error) {
	if c == nil {
		return nil, errors.New("music credentials required")
	}
	return &multiuserAuthPreview{credentials: c, origin: origin, slots: make(chan struct{}, 16)}, nil
}

func (a *multiuserAuthPreview) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if handleCORS(w, r, a.origin) {
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST, OPTIONS")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/rest/") {
		http.NotFound(w, r)
		return
	}
	cmd := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")
	if cmd == "" || strings.Contains(cmd, "/") {
		http.NotFound(w, r)
		return
	}
	if len(r.URL.RawQuery) > 16384 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		failure(w, url.Values{}, 10, "Invalid parameters")
		return
	}
	q := r.Form
	if len(q["f"]) > 1 || (q.Get("f") != "" && q.Get("f") != "xml" && q.Get("f") != "json") {
		failure(w, q, 0, "Unsupported response format")
		return
	}
	// Public discovery does not authenticate, or expose account information.
	if cmd == "getOpenSubsonicExtensions" {
		if q.Get("f") == "json" {
			respond(w, q, M{"openSubsonicExtensions": []M{{"name": "apiKeyAuthentication", "versions": []int{1}}}})
		} else {
			respond(w, q, M{"openSubsonicExtensions": []M{{"name": "apiKeyAuthentication", "versions": []M{{"value": 1}}}}})
		}
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Authentication temporarily unavailable", 429)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	p, err := a.credentials.AuthenticateMusic(ctx, q)
	if err != nil {
		switch {
		case errors.Is(err, identity.ErrUnauthorized), errors.Is(err, identity.ErrSubsonicConflict), errors.Is(err, identity.ErrSubsonicKey):
			if !a.failures.Allow() {
				w.Header().Set("Retry-After", "2")
				http.Error(w, "Too many authentication failures", 429)
				return
			}
			switch {
			case errors.Is(err, identity.ErrSubsonicConflict):
				failure(w, q, 43, "Multiple conflicting authentication mechanisms provided")
			case errors.Is(err, identity.ErrSubsonicKey):
				failure(w, q, 44, "Invalid API key")
			default:
				failure(w, q, 40, "Wrong username or password")
			}
		default:
			http.Error(w, "Authentication unavailable", 503)
		}
		return
	}
	if p.ID == "" || p.Username == "" {
		failure(w, q, 40, "Wrong username or password")
		return
	}
	switch cmd {
	case "ping":
		respond(w, q, M{})
	case "getLicense":
		respond(w, q, M{"license": M{"valid": true}})
	case "tokenInfo":
		if q.Get("apiKey") == "" {
			failure(w, q, 44, "Invalid API key")
			return
		}
		respond(w, q, M{"tokenInfo": M{"username": p.Username}})
	case "getUser":
		if len(q["username"]) != 1 || q.Get("username") != p.Username {
			failure(w, q, 50, "User is not authorized for this operation")
			return
		}
		respond(w, q, M{"user": M{"username": p.Username, "adminRole": false, "streamRole": false, "downloadRole": false, "settingsRole": false, "playlistRole": false, "uploadRole": false, "coverArtRole": false, "commentRole": false, "podcastRole": false, "jukeboxRole": false, "shareRole": false, "videoConversionRole": false, "scrobblingEnabled": false}})
	default:
		failure(w, q, 0, "Music commands are not available in the authentication preview")
	}
}
