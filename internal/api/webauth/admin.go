package webauth

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
)

const adminPath = "/browse/auth/admin"
const adminActionPath = "/browse/auth/admin/action"

type adminBackend interface {
	AdminAccounts(context.Context, string, string) (identity.AdminPage, error)
	AdminMemberAction(context.Context, string, string, int64, string, string) error
}

// EnableAdmin is called before serving requests.
func (h *Handler) EnableAdmin() error {
	b, ok := h.service.(adminBackend)
	if !ok {
		return errors.New("admin requires account management service")
	}
	h.admin = b
	return nil
}

var adminScreen = template.Must(template.New("admin").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Directfin · Administration</title><link rel="icon" href="/browse/favicon.svg"><link rel="stylesheet" href="/browse/auth/style.css"><script src="/browse/auth/profile.js" defer></script></head>
<body><main class="auth-card profile-card admin-card"><img class="logo" src="/browse/logo.svg" alt="Directfin"><p class="tagline">Less server. More media.</p>
<header class="account-heading"><div><h1>Administration</h1><p>Manage member accounts. Administrator accounts and roles are managed by the operator or identity provider.</p></div><nav class="account-nav" aria-label="Administration navigation"><a href="/browse/auth/session">Back to your account</a><a href="/browse/">Library</a></nav></header>{{if .Updated}}<p class="notice" role="status">Account updated. Previous sessions are invalidated. Disable, revoke and reset actions also revoke music credentials.</p>{{end}}
{{if .Created}}<p class="notice" role="status">Member account created.</p>{{end}}
{{if .CanCreate}}<section class="account-panel"><details><summary>Create user</summary><p>Create a local member account. Administrator roles remain operator-managed. Choose the initial library permissions.</p><form method="post" action="/browse/auth/admin/action"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="create"><input type="hidden" name="permission-form" value="1"><label>Username <input name="username" required maxlength="64" autocomplete="off"></label><label>Display name (optional) <input name="display-name" maxlength="256" autocomplete="off"></label><label>Password <input id="create-member-password" name="password" type="password" required minlength="12" maxlength="1024" autocomplete="new-password"></label><div class="button-row"><button type="button" data-reveal="create-member-password" aria-controls="create-member-password" aria-pressed="false">Show password</button><button type="button" data-copy="create-member-password" data-secret>Copy password</button></div><label>Confirm password <input name="confirm" type="password" required minlength="12" maxlength="1024" autocomplete="new-password"></label><fieldset><legend>Library permissions</legend><label><span><input type="checkbox" name="movies" value="1"> Movies</span></label><label><span><input type="checkbox" name="tv" value="1"> TV shows</span></label><label><span><input type="checkbox" name="local-music" value="1"> Local music</span></label><label><span><input type="checkbox" name="remote-music" value="1"> Remote music</span></label></fieldset><button class="primary" type="submit">Create member</button></form></details></section>{{end}}
<div class="admin-grid">{{range .Page.Accounts}}<section class="account-panel"><h3>{{.Username}}</h3><p class="muted">{{.DisplayName}} · {{.Role}}</p><p>{{if .Disabled}}<span class="state-disabled">Disabled</span>{{else}}<span class="state-active">Active</span>{{end}} · {{if .PasswordSet}}Password configured{{else}}No media password{{end}}</p>{{if eq .Role "member"}}
{{if $.Invidious}}<details><summary>Remote video</summary><p>Remote video: {{if .RemoteVideo}}Allowed{{else}}Not allowed{{end}}. Invidious also requires Remote music permission. Changing this setting signs the member out and invalidates their Invidious key.</p><form method="post" action="/browse/auth/admin/action"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="revision" value="{{.Revision}}">{{if .RemoteVideo}}<button name="action" value="remote-video-disable" data-confirm="Disable remote video and invalidate the member’s Invidious key?">Disable remote video</button>{{else}}<button name="action" value="remote-video-enable" data-confirm="Enable remote video and invalidate the member’s Invidious key?">Enable remote video</button>{{end}}</form></details>{{end}}
<details><summary>Library permissions</summary><p class="muted">These permissions apply to Jellyfin, Emby, Subsonic and the web library. Saving signs this member out of current Directfin sessions. Music app credentials remain active and use the updated permissions.</p><form method="post" action="/browse/auth/admin/action" data-confirm="Save library permissions for {{.Username}} and invalidate current Directfin sessions?"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="revision" value="{{.Revision}}"><input type="hidden" name="action" value="permissions"><input type="hidden" name="permission-form" value="1"><label><span><input type="checkbox" name="movies" value="1"{{if .Permissions.Movies}} checked{{end}}> Movies</span></label><label><span><input type="checkbox" name="tv" value="1"{{if .Permissions.TV}} checked{{end}}> TV shows</span></label><label><span><input type="checkbox" name="local-music" value="1"{{if .Permissions.LocalMusic}} checked{{end}}> Local music</span></label><label><span><input type="checkbox" name="remote-music" value="1"{{if .Permissions.RemoteMusic}} checked{{end}}> Remote music</span></label><button type="submit">Save library permissions</button></form></details>
<details><summary>Account access and sessions</summary><p class="muted">Disabling prevents new sign-ins. Disabling or revoking sessions also deletes both music credentials. A permitted user can sign in again and generate replacements.</p><form method="post" action="/browse/auth/admin/action"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="revision" value="{{.Revision}}">{{if .Disabled}}<button name="action" value="enable" data-confirm="Enable account {{.Username}}?">Enable account</button>{{else}}<button class="danger" name="action" value="disable" data-confirm="Disable account {{.Username}} and revoke its sessions and music credentials?">Disable account and revoke sessions</button>{{end}}<button name="action" value="revoke" data-confirm="Revoke all Directfin sessions for {{.Username}} and revoke its music credentials?">Revoke all sessions and music credentials</button></form></details>
<details><summary>Reset media password</summary><p>Set a replacement password. Share it privately with the user. This revokes all existing sessions and music credentials.</p><form method="post" action="/browse/auth/admin/action" data-confirm="Reset the media password for {{.Username}} and revoke its sessions and music credentials?"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="revision" value="{{.Revision}}"><input type="hidden" name="action" value="reset"><label>New password <input id="reset-{{.ID}}" name="password" type="password" required minlength="12" maxlength="1024" autocomplete="new-password"></label><div class="button-row"><button type="button" data-reveal="reset-{{.ID}}" aria-controls="reset-{{.ID}}" aria-pressed="false">Show new password</button><button type="button" data-copy="reset-{{.ID}}" data-secret>Copy new password</button></div><label>Confirm password <input name="confirm" type="password" required minlength="12" maxlength="1024" autocomplete="new-password"></label><button class="danger" type="submit">Reset password and revoke sessions</button></form></details>{{else}}<p class="muted">Protected administrator account.</p>{{end}}</section>{{else}}<p>No accounts on this page.</p>{{end}}</div>
<nav class="account-nav pagination" aria-label="Account pages"><a href="/browse/auth/admin">First page</a>{{if .Page.Next}}<a href="/browse/auth/admin?after={{.Page.Next}}">Next page</a>{{end}}</nav><p id="copy-status" class="copy-status" role="status" aria-live="polite"></p></main></body></html>`))

func (h *Handler) serveAdmin(w http.ResponseWriter, r *http.Request) {
	if h.admin == nil {
		http.NotFound(w, r)
		return
	}
	want := http.MethodGet
	if r.URL.Path == adminActionPath {
		want = http.MethodPost
	}
	if r.Method != want {
		w.Header().Set("Allow", want)
		http.Error(w, "Method not allowed", 405)
		return
	}
	p, err := h.ResolveRequest(r)
	if errors.Is(err, identity.ErrUnauthorized) {
		if want == http.MethodGet {
			http.Redirect(w, r, loginPath, 303)
		} else {
			authError(w, err)
		}
		return
	}
	if err != nil {
		authError(w, err)
		return
	}
	if p.Role != identity.RoleAdmin {
		http.Error(w, "Forbidden", 403)
		return
	}
	token := h.readCookie(r, sessionCookie)
	if want == http.MethodGet {
		page, err := h.admin.AdminAccounts(r.Context(), token, r.URL.Query().Get("after"))
		if err != nil {
			adminError(w, err)
			return
		}
		nonce, err := h.csrf(w, r)
		if err != nil {
			authError(w, err)
			return
		}
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; script-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		_ = adminScreen.Execute(w, struct {
			Page      identity.AdminPage
			CSRF      string
			Updated   bool
			CanCreate bool
			Created   bool
			Invidious bool
		}{page, nonce, r.URL.Query().Get("updated") == "1", h.canCreateMember(), r.URL.Query().Get("created") == "1", h.invidious != nil})
		return
	}
	if !h.form(w, r) {
		return
	}
	if r.PostForm.Get("action") == "create" {
		h.createMember(w, r, token)
		return
	}
	one := func(name string) (string, bool) {
		v := r.PostForm[name]
		if len(v) != 1 {
			return "", false
		}
		return v[0], true
	}
	id, ok1 := one("id")
	revText, ok2 := one("revision")
	action, ok3 := one("action")
	rev, e := strconv.ParseInt(revText, 10, 64)
	if !ok1 || !ok2 || !ok3 || e != nil {
		adminError(w, identity.ErrInvalid)
		return
	}
	password := ""
	if action == "reset" {
		var ok bool
		password, ok = one("password")
		confirm, ok2 := one("confirm")
		if !ok || !ok2 || password != confirm {
			adminError(w, identity.ErrInvalid)
			return
		}
	} else if len(r.PostForm["password"]) != 0 || len(r.PostForm["confirm"]) != 0 {
		adminError(w, identity.ErrInvalid)
		return
	}
	if action == "permissions" {
		mask, ok := permissionForm(r.PostForm)
		if !ok {
			adminError(w, identity.ErrInvalid)
			return
		}
		action = identity.LibraryPermissionAction(mask)
	} else if action == "remote-video-enable" || action == "remote-video-disable" {
		if h.invidious == nil {
			http.Error(w, "Invidious unavailable", 403)
			return
		}
	} else if action != "disable" && action != "enable" && action != "revoke" && action != "reset" {
		adminError(w, identity.ErrInvalid)
		return
	}
	if err = h.admin.AdminMemberAction(r.Context(), token, id, rev, action, password); err != nil {
		adminError(w, err)
		return
	}
	http.Redirect(w, r, adminPath+"?updated=1", 303)
}

func adminError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		http.Error(w, "Forbidden", 403)
	case errors.Is(err, identity.ErrInvalid):
		http.Error(w, "Invalid account action or password; return to the account directory and try again", 400)
	case errors.Is(err, identity.ErrNotFound):
		http.Error(w, "Account not found", 404)
	case errors.Is(err, identity.ErrConflict):
		http.Error(w, "Account changed; reload the account directory and try again", 409)
	default:
		authError(w, err)
	}
}

// A form marker distinguishes an intentionally empty selection from a missing form.
func permissionForm(values url.Values) (identity.LibraryPermissions, bool) {
	if v := values["permission-form"]; len(v) != 1 || v[0] != "1" {
		return 0, false
	}
	var mask identity.LibraryPermissions
	for _, field := range []struct {
		name string
		bit  identity.LibraryPermissions
	}{
		{"movies", identity.LibraryMovies}, {"tv", identity.LibraryTV}, {"local-music", identity.LibraryLocalMusic}, {"remote-music", identity.LibraryRemoteMusic},
	} {
		v, present := values[field.name]
		if !present {
			continue
		}
		if len(v) != 1 || v[0] != "1" {
			return 0, false
		}
		mask |= field.bit
	}
	return mask, true
}
