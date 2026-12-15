package web

import (
	"directfin/internal/api/invidious"
	"directfin/internal/api/subsonic"
	"directfin/internal/api/webauth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// multiuserBrowser is a separate entry point, not a modification of legacy
// shared credentials. Only this wrapper creates session-authenticated adapters.
type multiuserBrowser struct {
	store        *library.Store
	auth         *webauth.Handler
	music        bool
	remote       *subsonic.RemoteMusic
	videoViews   library.VideoViewCache
	castGrants   *identity.CastGrants
	castBase     string
	youtube      *invidious.Adapter
	sponsorBlock *sponsorBlockClient
}

func NewMultiuserBrowser(store *library.Store, auth *webauth.Handler) (http.Handler, error) {
	return NewMultiuserBrowserWithMusic(store, auth, false, nil)
}

// NewMultiuserBrowserWithMusic shares the same immutable index and bounded
// remote provider as Subsonic. No application credentials are needed in a browser.
func NewMultiuserBrowserWithMusic(store *library.Store, auth *webauth.Handler, music bool, remote *subsonic.RemoteMusic) (http.Handler, error) {
	if store == nil || auth == nil || (!music && remote != nil) {
		return nil, errors.New("multiuser browser requires a library and web authentication")
	}
	auth.EnableLibraryLanding()
	return &multiuserBrowser{store: store, auth: auth, music: music, remote: remote}, nil
}

func (b *multiuserBrowser) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	p := r.URL.Path
	if strings.HasPrefix(p, castReceiverPrefix) {
		if b.castGrants == nil {
			http.NotFound(w, r)
			return
		}
		b.serveCastReceiver(w, r)
		return
	}
	if strings.HasPrefix(p, "/browse/auth/") {
		b.auth.ServeHTTP(w, r)
		return
	}
	// Explicit allowlist: public static files only, never the Cast sender.
	switch p {
	case "/browse/style.css", "/browse/browse.js", "/browse/logo.svg", "/browse/favicon.svg":
		(&Adapter{Store: b.store}).ServeHTTP(w, r)
		return
	}
	musicRoute := b.music && (p == "/browse/music" || strings.HasPrefix(p, "/browse/audio/") || strings.HasPrefix(p, "/browse/music-art/"))
	castPage := b.castGrants != nil && p == "/browse/cast"
	youtubeRoute := b.youtube != nil && strings.HasPrefix(p, youtubeRoot)
	page := castPage || p == "/browse" || p == "/browse/" || (youtubeRoute && p == youtubeRoot) || (musicRoute && p == "/browse/music" && r.URL.Query().Get("kind") != "lyrics")
	if !page && !musicRoute && !youtubeRoute && !strings.HasPrefix(p, "/browse/art/") && !strings.HasPrefix(p, "/browse/media/") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !(youtubeRoute && (p == youtubeRoot+"history" || p == youtubeRoot+"subscriptions" || p == youtubeRoot+"playlists" || p == youtubeRoot+"watch_later") && r.Method == http.MethodPost) {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A legacy signed URL is not an authentication mechanism here, even when
	// paired with a cookie. The browser generates clean same-origin URLs.
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Invalid parameters", http.StatusBadRequest)
		return
	}
	for k := range q {
		if strings.EqualFold(k, "grant") || strings.EqualFold(k, "api_key") || strings.EqualFold(k, "apiKey") {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	}
	principal, err := b.auth.ResolveRequest(r)
	if errors.Is(err, identity.ErrUnauthorized) {
		if page && r.Method == http.MethodGet {
			http.Redirect(w, r, "/browse/auth/login", http.StatusSeeOther)
		} else {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		}
		return
	}
	if err != nil {
		if errors.Is(err, identity.ErrBusy) {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Authentication temporarily unavailable", 429)
		} else {
			http.Error(w, "Authentication unavailable", http.StatusServiceUnavailable)
		}
		return
	}
	if principal.ID == "" || principal.Username == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	mask, err := b.auth.LibraryAccess(r.Context(), principal)
	if err != nil || !mask.Valid() {
		if errors.Is(err, identity.ErrUnauthorized) {
			http.Error(w, "Unauthorized", 401)
		} else if errors.Is(err, identity.ErrBusy) {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Authorization temporarily unavailable", 429)
		} else {
			http.Error(w, "Authorization unavailable", 503)
		}
		return
	}
	youtubeAllowed := false
	if b.youtube != nil && (page || youtubeRoute) {
		if youtubeRoute {
			if !b.youtubeRecheck(w, r) {
				return
			}
			nav := view{}
			if p == youtubeRoot && r.Method == http.MethodGet {
				// Use the same permission-filtered library and account menu as other pages.
				filtered, remote, music := b.permissionView(mask)
				csrf, err := b.auth.LibraryFormToken(w, r)
				if err != nil {
					http.Error(w, "Account menu unavailable", 503)
					return
				}
				if csrf != "" {
					w.Header().Set("Referrer-Policy", "same-origin")
				}
				nav = view{AccountUser: principal.Username, Title: "YouTube", Music: music,
					RemoteMusic: remote != nil, Cast: b.castGrants != nil, SearchAction: youtubeRoot}
				a := &Adapter{Youtube: true, accountCSRF: csrf, accountAdmin: principal.Role == identity.RoleAdmin}
				x := filtered.Load()
				if x == nil {
					x = &library.Index{}
				}
				a.decorateView(x, &nav, "")
				nav.Active = "youtube"
			}
			b.serveYoutube(w, r, nav, principal.ID)
			return
		}
		// Fail closed for the optional navigation link without breaking existing pages.
		youtubeAllowed, _ = b.auth.YoutubeAccess(r)
	}
	// No legacy credentials or public artwork are copied. Every request
	// (including a seek) must resolve the browser session again. Do not pass
	// incoming account headers into the library/provider dispatcher.
	clean := r.Clone(r.Context())
	for _, key := range []string{"Cookie", "Authorization", "X-Emby-Token", "X-MediaBrowser-Token", "X-Emby-Authorization", "Referer"} {
		clean.Header.Del(key)
	}
	view, remote, music := b.permissionView(mask)
	if musicRoute && !music {
		http.NotFound(w, r)
		return
	}
	if p == "/browse/music" && q.Get("kind") == "lyrics" {
		x := view.Load()
		if x != nil && x.Music != nil {
			id := q.Get("id")
			if x.Music.Tracks[id] == nil && !(remote != nil && subsonic.IsRemoteTrack(id)) {
				http.NotFound(w, r)
				return
			}
		}
	}
	if castPage {
		b.serveCastController(w, r, view.Load(), remote, music)
		return
	}
	var csrf string
	if page {
		csrf, err = b.auth.LibraryFormToken(w, r)
		if err != nil {
			http.Error(w, "Account menu unavailable", 503)
			return
		}
	}
	(&Adapter{Store: view, sessionUser: principal.Username, accountCSRF: csrf, accountAdmin: principal.Role == identity.RoleAdmin, Music: music, Youtube: youtubeAllowed, Remote: remote, Cast: b.castGrants != nil && page, CastBase: b.castBase}).ServeHTTP(privateBrowserWriter{w}, clean)
}

// Media helpers may replace Cache-Control for artwork. Force no-store at the
// response boundary, without changing single-user cache behavior.
type privateBrowserWriter struct{ http.ResponseWriter }

func (w privateBrowserWriter) WriteHeader(code int) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.ResponseWriter.WriteHeader(code)
}
func (w privateBrowserWriter) Write(p []byte) (int, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	return w.ResponseWriter.Write(p)
}
func (w privateBrowserWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
