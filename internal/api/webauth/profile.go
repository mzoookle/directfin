package webauth

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"html/template"
	"net/http"
)

const passwordPath = "/browse/auth/password"
const profileScriptPath = "/browse/auth/profile.js"

type profileBackend interface {
	Profile(context.Context, string) (identity.AccountProfile, error)
	ChangeMediaPassword(context.Context, string, string, string) error
}
type profileConfig struct {
	backend        profileBackend
	jellyfin, emby bool
}

// EnableProfile is called once at startup. URLs come only from the configured
// public origin and fixed protocol routes, never request headers.
func (h *Handler) EnableProfile(jellyfin, emby bool) error {
	b, ok := h.service.(profileBackend)
	if !ok {
		return errors.New("profile requires account management service")
	}
	h.profile = &profileConfig{backend: b, jellyfin: jellyfin, emby: emby}
	return nil
}

type connection struct {
	Name, URL, Detail string
	Enabled           bool
}

func (h *Handler) connections() []connection {
	return []connection{
		{"Jellyfin", h.origin + "/jellyfin", "Username and media password", h.profile.jellyfin},
		{"Emby", h.origin + "/emby", "Username and media password", h.profile.emby},
		{"Web", h.origin + "/browse/", "Browser login", true},
		{Name: "Subsonic / OpenSubsonic", Detail: "Not yet available in multiuser mode"},
		{Name: "Plex", Detail: "Not yet available in multiuser mode"},
		{Name: "Chromecast", Detail: "Not yet available in multiuser mode"},
		{Name: "DLNA", Detail: "Not yet available in multiuser mode"},
	}
}

var profileScreen = template.Must(template.New("profile").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Directfin · Profile</title><link rel="icon" href="/browse/favicon.svg"><link rel="stylesheet" href="/browse/auth/style.css"><script src="/browse/auth/profile.js" defer></script></head>
<body><main class="auth-card profile-card"><img class="logo" src="/browse/logo.svg" alt="Directfin"><p class="tagline">Less server. More media.</p>
<h1>Your account</h1><p>{{.Account.DisplayName}} ({{.Account.Role}})</p><label>Username <input id="account-user" readonly value="{{.Account.Username}}"></label><button type="button" data-copy="account-user">Copy username</button>
<a class="primary" href="/browse/">Continue to library</a>
<h2>Media password</h2>{{if .Account.PasswordSet}}<p>Password configured. Existing passwords cannot be displayed or recovered.</p>{{else}}<p>No media password is configured. Set one to connect compatible media clients.</p>{{end}}
<p>This is your Directfin password, not your identity-provider password. Saving a password signs you out of all your Directfin sessions and media clients.</p>
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
<form method="post" action="/browse/auth/password"><input type="hidden" name="csrf" value="{{.CSRF}}">
{{if .Account.PasswordSet}}<label>Current media password <input type="password" name="current" autocomplete="current-password" required maxlength="1024"></label>{{end}}
<label>New media password <input id="new-password" type="password" name="password" autocomplete="new-password" required minlength="12" maxlength="1024"></label>
<button type="button" data-reveal="new-password">Show / hide new password</button><button type="button" data-copy="new-password">Copy new password</button>
<label>Confirm password <input type="password" name="confirm" autocomplete="new-password" required minlength="12" maxlength="1024"></label><button class="primary" type="submit">Save password and sign out</button></form>
<h2>API connection center</h2><p>Use your Directfin username and media password for enabled media APIs.</p>
{{range $i,$c:=.Connections}}<section><h3>{{$c.Name}} · {{if $c.Enabled}}Enabled{{else}}Disabled{{end}}</h3><p>{{$c.Detail}}</p>{{if $c.Enabled}}<label>Server URL <input id="connection-{{$i}}" value="{{$c.URL}}" readonly></label><button type="button" data-copy="connection-{{$i}}">Copy server URL</button>{{else}}<button type="button" disabled>Unavailable</button>{{end}}</section>{{end}}
<p id="copy-status" role="status"></p><form method="post" action="/browse/auth/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign out</button></form></main></body></html>`))

func (h *Handler) renderProfile(w http.ResponseWriter, r *http.Request, p identity.AccountProfile, status int, message string) {
	nonce, err := h.csrf(w, r)
	if err != nil {
		authError(w, err)
		return
	}
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; script-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = profileScreen.Execute(w, struct {
		Account     identity.AccountProfile
		CSRF, Error string
		Connections []connection
	}{p, nonce, message, h.connections()})
}

func (h *Handler) serveProfile(w http.ResponseWriter, r *http.Request) {
	if h.profile == nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == profileScriptPath {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", 405)
			return
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(profileScript))
		}
		return
	}
	want := http.MethodGet
	if r.URL.Path == passwordPath {
		want = http.MethodPost
	}
	if r.Method != want {
		w.Header().Set("Allow", want)
		http.Error(w, "Method not allowed", 405)
		return
	}
	token := h.readCookie(r, sessionCookie)
	if token == "" {
		if want == http.MethodGet {
			http.Redirect(w, r, loginPath, 303)
		} else {
			authError(w, identity.ErrUnauthorized)
		}
		return
	}
	p, err := h.profile.backend.Profile(r.Context(), token)
	if err != nil {
		if want == http.MethodGet && errors.Is(err, identity.ErrUnauthorized) {
			h.clearCookie(w, sessionCookie)
			http.Redirect(w, r, loginPath, 303)
			return
		}
		authError(w, err)
		return
	}
	if want == http.MethodGet {
		h.renderProfile(w, r, p, 200, "")
		return
	}
	if !h.form(w, r) {
		return
	}
	current, next, confirm := r.PostForm["current"], r.PostForm["password"], r.PostForm["confirm"]
	if len(current) > 1 || len(next) != 1 || len(confirm) != 1 || next[0] != confirm[0] || (p.PasswordSet && len(current) != 1) {
		h.renderProfile(w, r, p, 400, "Passwords do not match or required fields are missing.")
		return
	}
	old := ""
	if len(current) == 1 {
		old = current[0]
	}
	err = h.profile.backend.ChangeMediaPassword(r.Context(), token, old, next[0])
	switch {
	case errors.Is(err, identity.ErrInvalid):
		h.renderProfile(w, r, p, 400, "Password must be 12–1024 bytes and contain no line breaks or NUL characters.")
	case errors.Is(err, identity.ErrUnauthorized):
		// A bad current password or a revoked session; never render account details
		// from a now-invalid session.
		if fresh, e := h.profile.backend.Profile(r.Context(), token); e == nil {
			h.renderProfile(w, r, fresh, 401, "Current password is incorrect.")
		} else {
			authError(w, e)
		}
	case errors.Is(err, identity.ErrConflict):
		http.Error(w, "Account changed; sign in again", 409)
	case err != nil:
		authError(w, err)
	default:
		h.clearCookie(w, sessionCookie)
		h.clearCookie(w, csrfCookie)
		h.cancelOIDC(w, r)
		http.Redirect(w, r, loginPath, http.StatusSeeOther)
	}
}

const profileScript = `'use strict';
const statusText = s => { document.getElementById('copy-status').textContent = s; };
document.querySelectorAll('[data-reveal]').forEach(b => b.addEventListener('click', () => { const el = document.getElementById(b.dataset.reveal); el.type = el.type === 'password' ? 'text' : 'password'; }));
document.querySelectorAll('[data-copy]').forEach(b => b.addEventListener('click', async () => {
 const el = document.getElementById(b.dataset.copy); if (!el || !el.value) return;
 try { if (!navigator.clipboard) throw new Error('Clipboard unavailable'); await navigator.clipboard.writeText(el.value); statusText('Copied. Clear your clipboard after using a password.'); }
 catch (_) { el.focus(); el.select(); statusText('Clipboard unavailable. Use your browser copy shortcut to copy the selected text.'); }
}));`
