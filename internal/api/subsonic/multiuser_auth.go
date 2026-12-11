package subsonic

import (
	"context"
	"directfin/internal/auth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type musicAuthenticator interface {
	AuthenticateMusic(context.Context, url.Values) (identity.Principal, error)
}

// Authentication is always performed here. A nil library keeps the isolated
// authentication preview available for tests; the live server installs a
// read-only command dispatcher without legacy credentials.
type multiuserAuthPreview struct {
	credentials musicAuthenticator
	origin      string
	slots       chan struct{}
	failures    auth.Limiter
	library     *Adapter
	access      func(context.Context, identity.Principal) (identity.LibraryPermissions, error)
}

func NewMultiuserAuthPreview(c *identity.SubsonicCredentials, origin string) (http.Handler, error) {
	if c == nil {
		return nil, errors.New("music credentials required")
	}
	return &multiuserAuthPreview{credentials: c, origin: origin, slots: make(chan struct{}, 16)}, nil
}

// NewMultiuserMusic shares the immutable index and optional bounded provider.
// It cannot fall back to shared credentials: only the authenticated command
// dispatcher is reachable, and the adapter holds no account password/token.
func NewMultiuserMusic(c *identity.SubsonicCredentials, store *library.Store, origin string, remote *RemoteMusic) (*multiuserAuthPreview, error) {
	if c == nil || store == nil {
		return nil, errors.New("music credentials and library required")
	}
	return &multiuserAuthPreview{credentials: c, origin: origin, slots: make(chan struct{}, 16), library: &Adapter{Store: store, Remote: remote}, access: c.LibraryAccess}, nil
}

// SetScanStatus is startup-only, before the monitor starts serving requests.
func (a *multiuserAuthPreview) SetScanStatus(fn func() (bool, int64)) {
	if a.library != nil {
		a.library.ScanStatus = fn
	}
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
		var versions any = []M{{"value": 1}}
		if q.Get("f") == "json" {
			versions = []int{1}
		}
		extensions := []M{{"name": "apiKeyAuthentication", "versions": versions}}
		if a.library != nil {
			extensions = append(extensions, M{"name": "songLyrics", "versions": versions})
		}
		respond(w, q, M{"openSubsonicExtensions": extensions})
		return
	}
	select {
	case a.slots <- struct{}{}:
	default:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Authentication temporarily unavailable", 429)
		return
	}
	p, err := func() (identity.Principal, error) {
		defer func() { <-a.slots }()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		return a.credentials.AuthenticateMusic(ctx, q)
	}()
	if err != nil {
		switch {
		case errors.Is(err, identity.ErrBusy):
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Authentication temporarily unavailable", 429)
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
	var mask identity.LibraryPermissions
	if a.library != nil {
		if a.access == nil {
			http.Error(w, "Authorization unavailable", 503)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		mask, err = a.access(ctx, p)
		cancel()
		if err != nil || !mask.Valid() {
			if errors.Is(err, identity.ErrUnauthorized) {
				failure(w, q, 40, "Wrong username or password")
			} else if errors.Is(err, identity.ErrBusy) {
				w.Header().Set("Retry-After", "2")
				http.Error(w, "Authorization temporarily unavailable", 429)
			} else {
				http.Error(w, "Authorization unavailable", 503)
			}
			return
		}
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
		respond(w, q, M{"user": M{"username": p.Username, "adminRole": false, "streamRole": mask.LocalMusic() || (mask.RemoteMusic() && a.library != nil && a.library.Remote != nil), "downloadRole": mask.LocalMusic(), "settingsRole": false, "playlistRole": false, "uploadRole": false, "coverArtRole": false, "commentRole": false, "podcastRole": false, "jukeboxRole": false, "shareRole": false, "videoConversionRole": false, "scrobblingEnabled": false}})
	default:
		if a.library == nil || !readOnlyMusicCommand(cmd) {
			failure(w, q, 0, "Endpoint not implemented")
			return
		}
		// The only reachable library dispatcher is read-only. Remove all raw
		// authentication data and do not hold a database admission slot while
		// sending the response. Cancellation remains tied to the client request.
		clean, params := musicDispatchRequest(r, q)
		if !mask.LocalMusic() && (!mask.RemoteMusic() || a.library.Remote == nil) && cmd == "getMusicFolders" {
			respond(w, q, M{"musicFolders": M{"musicFolder": []M{}}})
			return
		}
		view := a.library.permissionView(mask)
		// Do not return local metadata or ask a provider for a forbidden ID.
		if cmd == "getLyricsBySongId" && !view.permittedTrack(params.Get("id")) {
			failure(w, q, 70, "Data not found")
			return
		}
		view.serveCommands(privateMusicWriter{w}, clean, params, cmd)
	}
}
