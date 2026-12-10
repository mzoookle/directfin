package web

import (
	"directfin/internal/api/webauth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"errors"
	"net/http"
	"strings"
)

// multiuserBrowser is a separate entry point, not a modification of legacy
// shared credentials. Only this wrapper creates session-authenticated adapters.
type multiuserBrowser struct {
	store *library.Store
	auth  *webauth.Handler
}

func NewMultiuserBrowser(store *library.Store, auth *webauth.Handler) (http.Handler, error) {
	if store == nil || auth == nil {
		return nil, errors.New("multiuser browser requires a library and web authentication")
	}
	auth.EnableLibraryLanding()
	return &multiuserBrowser{store: store, auth: auth}, nil
}

func (b *multiuserBrowser) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	p := r.URL.Path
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
	page := p == "/browse" || p == "/browse/"
	if !page && !strings.HasPrefix(p, "/browse/art/") && !strings.HasPrefix(p, "/browse/media/") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A legacy signed URL is not an authentication mechanism here, even when
	// paired with a cookie. The browser generates clean same-origin URLs.
	for k := range r.URL.Query() {
		if strings.EqualFold(k, "grant") || strings.EqualFold(k, "api_key") {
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
		http.Error(w, "Authentication unavailable", http.StatusServiceUnavailable)
		return
	}
	if principal.ID == "" || principal.Username == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	// No legacy password/token, music, remote music, Cast or public artwork is
	// copied. Every new request (including a seek) must pass ResolveRequest again.
	(&Adapter{Store: b.store, sessionUser: principal.Username}).ServeHTTP(w, r)
}
