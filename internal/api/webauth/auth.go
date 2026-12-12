// Package webauth implements the multiuser browser authentication boundary.
package webauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"directfin/internal/identity"
	"encoding/hex"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	sessionCookie = "__Host-directfin-session"
	csrfCookie    = "__Host-directfin-csrf"
	loginPath     = "/browse/auth/login"
	sessionPath   = "/browse/auth/session"
	logoutPath    = "/browse/auth/logout"
)

// The interface is private: production callers must provide identity.Service.
type backend interface {
	Login(context.Context, string, string, string) (identity.Principal, string, error)
	Resolve(context.Context, string, string) (identity.Principal, error)
	Logout(context.Context, string, string) error
}

type Handler struct {
	service             backend
	origin              string
	oidc                *OIDCFlow
	oidcLogin           oidcLogin
	localDisabled       bool
	authorizationOrigin string
	landing             string
	profile             *profileConfig
	admin               adminBackend
	music               musicCredentialBackend
	invidious           *identity.InvidiousCredentials
	invidiousURL        string
	setup               *identity.Setup
}

// New requires a configured external HTTPS origin, not Host or forwarding headers.
// HTTPS can terminate at a trusted reverse proxy. Cookies are Secure by default; explicit HTTP mode is for isolated development only.
func New(service *identity.Service, origin string, allowHTTP ...bool) (*Handler, error) {
	if service == nil {
		return nil, errors.New("web authentication requires an identity service")
	}
	return newHandler(service, origin, allowHTTP...)
}

func newHandler(service backend, origin string, allowHTTP ...bool) (*Handler, error) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && len(allowHTTP) == 1 && allowHTTP[0])) || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(origin, "*\r\n\t ") || origin != u.Scheme+"://"+u.Host {
		return nil, errors.New("web authentication requires an exact HTTPS origin (HTTP only with development opt-in)")
	}
	return &Handler{service: service, origin: origin}, nil
}

func uniqueCookie(r *http.Request, name string) string {
	value := ""
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == name {
			count++
			value = c.Value
		}
	}
	if count != 1 {
		return ""
	}
	return value
}

// ResolveRequest accepts only the browser cookie, never a query token or API header.
func (h *Handler) ResolveRequest(r *http.Request) (identity.Principal, error) {
	token := h.readCookie(r, sessionCookie)
	if token == "" {
		return identity.Principal{}, identity.ErrUnauthorized
	}
	return h.service.Resolve(r.Context(), "web", token)
}

func (h *Handler) cookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: h.cookieName(name), Value: value, Path: "/", Secure: !h.insecureHTTP(), HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(lifetime / time.Second), Expires: time.Now().Add(lifetime).UTC()})
}
func (h *Handler) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: h.cookieName(name), Path: "/", Secure: !h.insecureHTTP(), HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0).UTC()})
}

func validNonce(v string) bool {
	if len(v) != 64 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}
func (h *Handler) csrf(w http.ResponseWriter, r *http.Request) (string, error) {
	if v := h.readCookie(r, csrfCookie); validNonce(v) {
		return v, nil
	}
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	v := hex.EncodeToString(b[:])
	h.cookie(w, csrfCookie, v, identity.WebSessionTTL)
	return v, nil
}

func (h *Handler) form(w http.ResponseWriter, r *http.Request) bool {
	// Explicit Origin check complements the host-only double-submit cookie.
	// Do not trust reverse-proxy-provided host or scheme values.
	if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.origin {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return false
	}
	values := r.PostForm["csrf"]
	token := h.readCookie(r, csrfCookie)
	if len(values) != 1 || !validNonce(token) || subtle.ConstantTimeCompare([]byte(token), []byte(values[0])) != 1 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false
	}
	return true
}

var screen = template.Must(template.New("auth").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Directfin · Account</title><link rel="icon" href="/browse/favicon.svg"><link rel="stylesheet" href="/browse/auth/style.css"></head>
<body><main class="auth-card"><img class="logo" src="/browse/logo.svg" alt="Directfin"><p class="tagline">Less server. More media.</p>
{{if .User}}<h1>Signed in</h1><p>{{.User}}</p>{{if .Library}}<a class="primary" href="/browse/">Continue to library</a>{{end}}<form method="post" action="/browse/auth/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign out</button></form>
{{else}}<h1>Sign in</h1>{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
{{if .Local}}<form method="post" action="/browse/auth/login"><input type="hidden" name="csrf" value="{{.CSRF}}"><label>Username <input name="username" required maxlength="64" autocomplete="username"></label><label>Password <input type="password" name="password" required maxlength="1024" autocomplete="current-password"></label><button class="primary" type="submit">Sign in</button></form>{{end}}
{{if .SSO}}<form method="post" action="/browse/auth/oidc/start"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign in with SSO</button></form>{{end}}{{end}}</main></body></html>`))

func (h *Handler) render(w http.ResponseWriter, status int, nonce, user, message string) {
	// no-referrer can turn the Origin of a browser form POST into "null".
	// Keep the exact Origin check and CSRF token; allow referrers only to self.
	// OIDC redirects and callbacks retain the default no-referrer policy.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if user == "" && h.authorizationOrigin != "" {
		// Permit only the configured IdP origin as a form redirect target.
		// Some browsers apply form-action to the resulting 303 navigation.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self' "+h.authorizationOrigin+"; frame-ancestors 'none'; base-uri 'none'")
	}
	w.WriteHeader(status)
	_ = screen.Execute(w, struct {
		CSRF, User, Error   string
		Local, SSO, Library bool
	}{nonce, user, message, !h.localDisabled, h.oidc != nil, h.landing != ""})
}
func authError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	case errors.Is(err, identity.ErrBusy), errors.Is(err, identity.ErrSessionLimit):
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Authentication temporarily unavailable", http.StatusTooManyRequests)
	default:
		http.Error(w, "Authentication unavailable", http.StatusServiceUnavailable)
	}
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	switch r.URL.Path {
	case "/browse/auth/style.css":
		serveLoginStyles(w, r)
	case oidcStartPath, oidcCallbackPath:
		if h.oidc == nil {
			http.NotFound(w, r)
			return
		}
		h.serveOIDC(w, r)
	case setupPath:
		h.serveSetup(w, r)
	case loginPath:
		switch r.Method {
		case http.MethodGet:
			if _, err := h.ResolveRequest(r); err == nil {
				http.Redirect(w, r, h.postLoginPath(), http.StatusSeeOther)
				return
			} else if !errors.Is(err, identity.ErrUnauthorized) {
				authError(w, err)
				return
			}
			if h.setup != nil && !(h.oidc != nil && r.URL.Query().Get("setup") == "skip") {
				available, err := h.setup.Available(r.Context())
				if err != nil {
					authError(w, err)
					return
				}
				if available {
					http.Redirect(w, r, setupPath, http.StatusSeeOther)
					return
				}
			}
			nonce, err := h.csrf(w, r)
			if err != nil {
				authError(w, err)
				return
			}
			h.render(w, http.StatusOK, nonce, "", "")
		case http.MethodPost:
			if h.localDisabled {
				http.Error(w, "Local web login disabled", http.StatusForbidden)
				return
			}
			if !h.form(w, r) {
				return
			}
			if _, err := h.ResolveRequest(r); err == nil {
				http.Redirect(w, r, h.postLoginPath(), http.StatusSeeOther)
				return
			} else if !errors.Is(err, identity.ErrUnauthorized) {
				authError(w, err)
				return
			}
			users, passwords := r.PostForm["username"], r.PostForm["password"]
			if len(users) != 1 || len(passwords) != 1 {
				http.Error(w, "Invalid form", http.StatusBadRequest)
				return
			}
			_, token, err := h.service.Login(r.Context(), "web", users[0], passwords[0])
			if errors.Is(err, identity.ErrUnauthorized) {
				h.render(w, http.StatusUnauthorized, h.readCookie(r, csrfCookie), "", "Invalid username or password")
				return
			}
			if err != nil {
				authError(w, err)
				return
			}
			h.cookie(w, sessionCookie, token, identity.WebSessionTTL)
			h.clearCookie(w, csrfCookie) // rotate nonce after successful authentication
			h.cancelOIDC(w, r)
			http.Redirect(w, r, h.postLoginPath(), http.StatusSeeOther)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	case musicPath:
		h.serveMusicCredentials(w, r)
	case invidiousPath:
		h.serveInvidious(w, r)
	case adminPath, adminActionPath:
		h.serveAdmin(w, r)
	case passwordPath, profileScriptPath:
		h.serveProfile(w, r)
	case sessionPath:
		if h.profile != nil {
			h.serveProfile(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p, err := h.ResolveRequest(r)
		if errors.Is(err, identity.ErrUnauthorized) {
			h.clearCookie(w, sessionCookie)
			http.Redirect(w, r, loginPath, http.StatusSeeOther)
			return
		}
		if err != nil {
			authError(w, err)
			return
		}
		nonce, err := h.csrf(w, r)
		if err != nil {
			authError(w, err)
			return
		}
		h.render(w, http.StatusOK, nonce, p.Username, "")
	case logoutPath:
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.form(w, r) {
			return
		}
		token := h.readCookie(r, sessionCookie)
		if token != "" {
			_, err := h.ResolveRequest(r)
			if err == nil {
				err = h.service.Logout(r.Context(), "web", token)
			}
			if err != nil && !errors.Is(err, identity.ErrUnauthorized) {
				authError(w, err)
				return
			}
		}
		h.clearCookie(w, sessionCookie)
		h.clearCookie(w, csrfCookie)
		h.cancelOIDC(w, r)
		http.Redirect(w, r, loginPath, http.StatusSeeOther)
	default:
		http.NotFound(w, r)
	}
}
