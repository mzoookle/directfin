package webauth

import (
	"directfin/internal/identity"
	"errors"
	"html/template"
	"net/http"
)

const setupPath = "/browse/auth/setup"

// EnableSetup is a startup-only option. Never enable it for SSO-only Web.
func (h *Handler) EnableSetup(service *identity.Service, token string) error {
	if h.localDisabled || h.service != service {
		return identity.ErrInvalid
	}
	setup, err := identity.NewSetup(service, token)
	if err != nil {
		return err
	}
	h.setup = setup
	return nil
}

var setupScreen = template.Must(template.New("setup").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Directfin · Welcome</title><link rel="icon" href="/browse/favicon.svg"><link rel="stylesheet" href="/browse/auth/style.css"></head>
<body><main class="auth-card"><img class="logo" src="/browse/logo.svg" alt="Directfin"><p class="tagline">Less server. More media.</p>
<h1>Welcome to Directfin</h1><p>Create your first administrator account. Your identity database is ready. This setup is available only while there are no accounts.</p>
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
<form method="post" action="/browse/auth/setup"><input type="hidden" name="csrf" value="{{.CSRF}}">
<label>Setup token <input type="password" name="token" required minlength="64" maxlength="64" autocomplete="off"></label>
<label>Username <input name="username" required maxlength="64" autocomplete="username"></label>
<label>Password <input type="password" name="password" required minlength="12" maxlength="1024" autocomplete="new-password"></label>
<label>Confirm password <input type="password" name="confirm" required minlength="12" maxlength="1024" autocomplete="new-password"></label>
<p class="muted">Use the independent setup token configured by your server operator. This account will have full library and administration access.</p><button class="primary" type="submit">Create administrator</button></form>
{{if .SSO}}<p><a class="primary" href="/browse/auth/login?setup=skip">Use existing SSO instead</a></p>{{end}}
</main></body></html>`))

func (h *Handler) renderSetup(w http.ResponseWriter, r *http.Request, status int, message string) {
	nonce, err := h.csrf(w, r)
	if err != nil {
		authError(w, err)
		return
	}
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = setupScreen.Execute(w, struct {
		CSRF, Error string
		SSO         bool
	}{nonce, message, h.oidc != nil})
}

func (h *Handler) serveSetup(w http.ResponseWriter, r *http.Request) {
	if h.setup == nil || h.localDisabled {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		http.Error(w, "Invalid request", 400)
		return
	}
	available, err := h.setup.Available(r.Context())
	if err != nil {
		authError(w, err)
		return
	}
	if !available {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		h.renderSetup(w, r, 200, "")
		return
	}
	if !h.form(w, r) {
		return
	}
	for k, v := range r.PostForm {
		if len(v) != 1 || (k != "csrf" && k != "token" && k != "username" && k != "password" && k != "confirm") {
			http.Error(w, "Invalid form", 400)
			return
		}
	}
	if len(r.PostForm) != 5 || r.PostForm.Get("password") != r.PostForm.Get("confirm") {
		h.renderSetup(w, r, 400, "Enter matching passwords and all required fields.")
		return
	}
	err = h.setup.Create(r.Context(), r.PostForm.Get("token"), r.PostForm.Get("username"), r.PostForm.Get("password"))
	switch {
	case err == nil:
		h.clearCookie(w, csrfCookie)
		h.cancelOIDC(w, r)
		// Do not issue a session on setup; use the ordinary login flow.
		http.Redirect(w, r, loginPath, http.StatusSeeOther)
	case errors.Is(err, identity.ErrConflict):
		http.NotFound(w, r)
	case errors.Is(err, identity.ErrInvalid):
		h.renderSetup(w, r, 400, "Use a valid username and a password of 12–1024 bytes.")
	case errors.Is(err, identity.ErrUnauthorized):
		h.renderSetup(w, r, 401, "Invalid setup token.")
	default:
		authError(w, err)
	}
}
