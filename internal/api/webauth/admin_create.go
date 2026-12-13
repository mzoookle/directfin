package webauth

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/url"
)

type adminCreateBackend interface {
	AdminCreateMember(context.Context, string, string, string, string, identity.LibraryPermissions) error
}

func (h *Handler) canCreateMember() bool {
	_, ok := h.admin.(adminCreateBackend)
	return ok && !h.localDisabled
}

func parseCreateMember(v url.Values) (identity.LibraryPermissions, bool) {
	for k, values := range v {
		if len(values) != 1 {
			return 0, false
		}
		switch k {
		case "csrf", "action", "username", "display-name", "password", "confirm", "permission-form", "movies", "tv", "local-music", "remote-music":
		default:
			return 0, false
		}
	}
	for _, k := range []string{"csrf", "action", "username", "display-name", "password", "confirm", "permission-form"} {
		if len(v[k]) != 1 {
			return 0, false
		}
	}
	if v.Get("action") != "create" || v.Get("password") != v.Get("confirm") {
		return 0, false
	}
	return permissionForm(v)
}

// Called only after the regular admin session and CSRF checks.
func (h *Handler) createMember(w http.ResponseWriter, r *http.Request, token string) {
	if !h.canCreateMember() {
		http.Error(w, "Local account creation unavailable", 403)
		return
	}
	mask, ok := parseCreateMember(r.PostForm)
	if !ok {
		adminError(w, identity.ErrInvalid)
		return
	}
	b := h.admin.(adminCreateBackend)
	err := b.AdminCreateMember(r.Context(), token, r.PostForm.Get("username"), r.PostForm.Get("display-name"), r.PostForm.Get("password"), mask)
	if errors.Is(err, identity.ErrConflict) {
		http.Error(w, "Username already exists; return to Administration and choose another username", 409)
		return
	}
	if err != nil {
		adminError(w, err)
		return
	}
	http.Redirect(w, r, adminPath+"?created=1", http.StatusSeeOther)
}
