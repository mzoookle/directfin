package webauth

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"html/template"
	"net/http"
)

const musicPath = "/browse/auth/music"

type musicCredentialBackend interface {
	Configured(context.Context, string) (bool, error)
	APIKeyConfigured(context.Context, string) (bool, error)
	Rotate(context.Context, string) (string, error)
	RotateAPIKey(context.Context, string) (string, error)
	Revoke(context.Context, string) error
	RevokeAPIKey(context.Context, string) error
}

// Startup only. No user ID or credential is taken from a request parameter.
func (h *Handler) EnableMusicCredentials(c *identity.SubsonicCredentials) error {
	if c == nil || h.profile == nil {
		return errors.New("music credentials require an enabled profile")
	}
	h.music = c
	return nil
}

var musicScreen = template.Must(template.New("music").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Directfin · Music credentials</title><link rel="icon" href="/browse/favicon.svg"><link rel="stylesheet" href="/browse/auth/style.css"><script src="/browse/auth/profile.js" defer></script></head><body><main class="auth-card profile-card"><img class="logo" src="/browse/logo.svg" alt="Directfin"><p class="tagline">Less server. More media.</p><header class="account-heading"><div><h1>Music credentials</h1><p>{{.Username}}</p></div><nav class="account-nav"><a href="/browse/auth/session">Back to your account</a><a href="/browse/">Library</a></nav></header><p>Authentication preview: playback and music browsing are not enabled yet. These credentials are separate from your media password.</p><label>Server URL <input readonly id="music-url" value="{{.Origin}}"></label><button type="button" data-copy="music-url">Copy server URL</button><label>Username <input readonly id="music-user" value="{{.Username}}"></label><button type="button" data-copy="music-user">Copy username</button>{{if .Secret}}<section class="account-panel"><h2>New {{.Kind}}</h2><p>Copy this value now. It will not be displayed again. Do not refresh or share this page.</p><label>Credential <input readonly type="password" id="new-music-secret" value="{{.Secret}}" autocomplete="off"></label><div class="button-row"><button type="button" data-reveal="new-music-secret" aria-controls="new-music-secret" aria-pressed="false">Show new password</button><button type="button" data-copy="new-music-secret" data-secret>Copy credential</button></div><a class="primary" href="/browse/auth/music">Done</a></section>{{end}}<div class="profile-grid"><section class="account-panel"><h2>Subsonic app password</h2><p>{{if .Password}}Configured{{else}}Not configured{{end}}</p><p>Use with your username in legacy clients.</p><form method="post" action="/browse/auth/music"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="primary" name="action" value="rotate-password" data-confirm="Generate a new app password? The previous one stops working.">Generate / rotate password</button><button name="action" value="revoke-password" data-confirm="Revoke the app password?" {{if not .Password}}disabled{{end}}>Revoke password</button></form></section><section class="account-panel"><h2>OpenSubsonic API key</h2><p>{{if .Key}}Configured{{else}}Not configured{{end}}</p><p>Use the API key alone, without a username or password.</p><form method="post" action="/browse/auth/music"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="primary" name="action" value="rotate-key" data-confirm="Generate a new API key? The previous one stops working.">Generate / rotate API key</button><button name="action" value="revoke-key" data-confirm="Revoke the API key?" {{if not .Key}}disabled{{end}}>Revoke API key</button></form></section></div><p id="copy-status" role="status" aria-live="polite"></p></main></body></html>`))

func (h *Handler) serveMusicCredentials(w http.ResponseWriter, r *http.Request) {
	if h.music == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	p, err := h.ResolveRequest(r)
	if errors.Is(err, identity.ErrUnauthorized) && r.Method == http.MethodGet {
		http.Redirect(w, r, loginPath, 303)
		return
	}
	if err != nil {
		authError(w, err)
		return
	}
	token := h.readCookie(r, sessionCookie)
	var secret, kind string
	if r.Method == http.MethodPost {
		if !h.form(w, r) {
			return
		}
		if len(r.PostForm["action"]) != 1 {
			http.Error(w, "Invalid action", 400)
			return
		}
		// All operations are bound to the authenticated session, not a supplied ID.
		switch r.PostForm.Get("action") {
		case "rotate-password":
			secret, err = h.music.Rotate(r.Context(), token)
			kind = "app password"
		case "rotate-key":
			secret, err = h.music.RotateAPIKey(r.Context(), token)
			kind = "API key"
		case "revoke-password":
			err = h.music.Revoke(r.Context(), token)
		case "revoke-key":
			err = h.music.RevokeAPIKey(r.Context(), token)
		default:
			http.Error(w, "Invalid action", 400)
			return
		}
		if err != nil {
			authError(w, err)
			return
		}
		if secret == "" {
			http.Redirect(w, r, musicPath, 303)
			return
		}
	}
	password, err := h.music.Configured(r.Context(), token)
	if err != nil {
		authError(w, err)
		return
	}
	key, err := h.music.APIKeyConfigured(r.Context(), token)
	if err != nil {
		authError(w, err)
		return
	}
	// Rotate the form nonce on successful generation. A refreshed POST cannot
	// silently generate another credential using the previously submitted nonce.
	if secret != "" {
		r2 := r.Clone(r.Context())
		r2.Header.Del("Cookie")
		r = r2
	}
	nonce, err := h.csrf(w, r)
	if err != nil {
		authError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; script-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	_ = musicScreen.Execute(w, struct {
		Username, Origin, CSRF, Secret, Kind string
		Password, Key                        bool
	}{p.Username, h.origin, nonce, secret, kind, password, key})
}
