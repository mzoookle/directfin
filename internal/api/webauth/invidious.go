package webauth

import (
	"directfin/internal/identity"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

const invidiousPath = "/browse/auth/invidious"

// EnableInvidious is called before the Web handler starts serving requests.
func (h *Handler) EnableInvidious(c *identity.InvidiousCredentials, origin string) error {
	u, err := url.Parse(origin)
	if c == nil || h.profile == nil || err != nil || u == nil || u.Scheme != "https" && !(u.Scheme == "http" && strings.HasPrefix(h.origin, "http://")) || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return identity.ErrInvalid
	}
	h.invidious = c
	h.invidiousURL = origin
	return nil
}

var invidiousScreen = template.Must(template.New("invidious").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Directfin · Invidious credentials</title><link rel="icon" href="/browse/favicon.svg"><link rel="stylesheet" href="/browse/auth/style.css"><script src="/browse/auth/profile.js" defer></script></head><body><main class="auth-card profile-card"><img class="logo" src="/browse/logo.svg" alt="Directfin"><p class="tagline">Less server. More media.</p><header class="account-heading"><div><h1>Invidious credentials</h1><p>{{.Username}}</p></div><nav class="account-nav"><a href="/browse/auth/session">Back to your account</a><a href="/browse/">Library</a></nav></header><label>Instance URL <input readonly id="invidious-url" value="{{.Origin}}"></label><p>Set the custom HTTP header <code>X-Directfin-API-Key</code> in Videre to your personal Invidious key. These credentials are independent of your OpenSubsonic credentials.</p>{{if .Secret}}<section class="account-panel"><h2>New API key</h2><p>Copy this key now. It cannot be displayed again.</p><label>API key <input readonly type="password" id="new-invidious-key" value="{{.Secret}}" autocomplete="off"></label><div class="button-row"><button type="button" data-reveal="new-invidious-key" aria-controls="new-invidious-key" aria-pressed="false">Show new key</button><button type="button" data-copy="new-invidious-key" data-secret>Copy API key</button></div><a class="primary" href="/browse/auth/invidious">Done</a></section>{{end}}<section class="account-panel"><h2>Invidious access</h2>{{if .Status.Allowed}}<p>{{if .Status.Configured}}API key configured{{else}}No active API key{{end}}. Changing your account revision, permissions or key can invalidate access.</p>{{else}}<p>Access is restricted. Ask an administrator to enable Remote video and Remote music.</p>{{end}}<form method="post" action="/browse/auth/invidious"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="primary" name="action" value="rotate" {{if not .Status.Allowed}}disabled{{end}} data-confirm="Generate a new Invidious key? The previous key and playback grants stop working.">Generate / rotate key</button><button name="action" value="revoke" data-confirm="Revoke your Invidious key?">Revoke key</button></form></section><p id="copy-status" role="status" aria-live="polite"></p></main></body></html>`))

func (h *Handler) serveInvidious(w http.ResponseWriter, r *http.Request) {
	if h.invidious == nil {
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
	secret := ""
	if r.Method == http.MethodPost {
		if !h.form(w, r) {
			return
		}
		if len(r.PostForm) != 2 || len(r.PostForm["action"]) != 1 {
			http.Error(w, "Invalid form", 400)
			return
		}
		switch r.PostForm.Get("action") {
		case "rotate":
			secret, err = h.invidious.Rotate(r.Context(), token)
		case "revoke":
			err = h.invidious.Revoke(r.Context(), token)
		default:
			http.Error(w, "Invalid action", 400)
			return
		}
		if errors.Is(err, identity.ErrInvidiousDenied) {
			http.Error(w, "Forbidden", 403)
			return
		}
		if err != nil {
			authError(w, err)
			return
		}
		if secret == "" {
			h.clearCookie(w, csrfCookie)
			http.Redirect(w, r, invidiousPath, 303)
			return
		}
		r = r.Clone(r.Context())
		r.Header.Del("Cookie")
	}
	status, err := h.invidious.Status(r.Context(), token)
	if err != nil {
		authError(w, err)
		return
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
	_ = invidiousScreen.Execute(w, struct {
		Username, Origin, CSRF, Secret string
		Status                         identity.InvidiousCredentialStatus
	}{p.Username, h.invidiousURL, nonce, secret, status})
}
