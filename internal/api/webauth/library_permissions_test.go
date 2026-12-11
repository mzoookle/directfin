package webauth

import (
	"context"
	"directfin/internal/identity"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLibraryPermissionForm(t *testing.T) {
	for i := 0; i < 16; i++ {
		v := url.Values{"permission-form": {"1"}}
		for n, field := range []string{"movies", "tv", "local-music", "remote-music"} {
			if i&(1<<n) != 0 {
				v.Set(field, "1")
			}
		}
		p, ok := permissionForm(v)
		if !ok || p != identity.LibraryPermissions(i) {
			t.Fatalf("mask %d got %d ok=%t", i, p, ok)
		}
	}
	for _, v := range []url.Values{nil, {"permission-form": {"1", "1"}}, {"permission-form": {"0"}}, {"permission-form": {"1"}, "movies": {"1", "1"}}, {"permission-form": {"1"}, "tv": {"0"}}} {
		if _, ok := permissionForm(v); ok {
			t.Fatal("accepted malformed permission form")
		}
	}
}

type permissionWebBackend struct {
	fakeAdminBackend
	lastAction string
	mask       identity.LibraryPermissions
}

func (f *permissionWebBackend) AdminAccounts(context.Context, string, string) (identity.AdminPage, error) {
	return identity.AdminPage{Accounts: []identity.AdminAccount{{ID: "member-id", Username: "member-user", Role: identity.RoleMember, Revision: 1, Permissions: f.mask}, {ID: "admin-id", Username: "admin-user", Role: identity.RoleAdmin, Revision: 1, Permissions: identity.LibraryAll}}}, nil
}
func (f *permissionWebBackend) AdminMemberAction(ctx context.Context, token, id string, rev int64, action, password string) error {
	f.lastAction = action
	return f.fakeAdminBackend.AdminMemberAction(ctx, token, id, rev, action, password)
}
func TestLibraryPermissionsWeb(t *testing.T) {
	for _, origin := range []string{"https://directfin.example.test", "http://localhost:8096"} {
		t.Run(origin, func(t *testing.T) {
			f := &permissionWebBackend{fakeAdminBackend: fakeAdminBackend{fakeProfileBackend: fakeProfileBackend{fakeBackend: fakeBackend{token: "private-session"}}, role: identity.RoleAdmin}, mask: identity.LibraryMovies | identity.LibraryLocalMusic}
			h, e := newHandler(f, origin, true)
			if e != nil {
				t.Fatal(e)
			}
			if e = h.EnableAdmin(); e != nil {
				t.Fatal(e)
			}
			session := &http.Cookie{Name: h.cookieName(sessionCookie), Value: f.token}
			call := func(method, path, from string, v url.Values, want int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, origin+path, strings.NewReader(v.Encode()))
				r.Header.Set("Origin", from)
				if method == "POST" {
					r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}
				for _, c := range cookies {
					r.AddCookie(c)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s: got %d want %d", path, w.Code, want)
				}
				return w
			}
			w := call("GET", adminPath, "", nil, 200, session)
			for _, part := range []string{`Library permissions`, `name="movies" value="1" checked`, `name="local-music" value="1" checked`, `name="tv" value="1">`, `name="remote-music" value="1">`} {
				if !strings.Contains(w.Body.String(), part) {
					t.Fatalf("missing %q", part)
				}
			}
			if strings.Count(w.Body.String(), `name="permission-form"`) != 1 {
				t.Fatal("administrator editing exposed")
			}
			var csrf *http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == h.cookieName(csrfCookie) {
					csrf = c
				}
			}
			if csrf == nil {
				t.Fatal("missing CSRF")
			}
			v := url.Values{"csrf": {csrf.Value}, "id": {"member-id"}, "revision": {"1"}, "action": {"permissions"}, "permission-form": {"1"}, "tv": {"1"}}
			call("POST", adminActionPath, "https://evil.test", v, 403, session, csrf)
			call("POST", adminActionPath, origin, v, 403, session)
			v.Add("tv", "1")
			call("POST", adminActionPath, origin, v, 400, session, csrf)
			v.Set("tv", "1")
			f.role = identity.RoleMember
			call("POST", adminActionPath, origin, v, 403, session, csrf)
			f.role = identity.RoleAdmin
			if f.actions != 0 {
				t.Fatal("unauthorized or malformed mutation reached backend")
			}
			call("POST", adminActionPath, origin, v, 303, session, csrf)
			if f.lastAction != "permissions:2" {
				t.Fatal("wrong permission action")
			}
			v.Del("tv")
			call("POST", adminActionPath, origin, v, 303, session, csrf)
			if f.lastAction != "permissions:0" {
				t.Fatal("explicit zero lost")
			}
		})
	}
}
