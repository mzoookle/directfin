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

type fakeAdminBackend struct {
	fakeProfileBackend
	role    identity.Role
	actions int
}

func (f *fakeAdminBackend) Resolve(ctx context.Context, p, t string) (identity.Principal, error) {
	v, e := f.fakeBackend.Resolve(ctx, p, t)
	v.Role = f.role
	return v, e
}
func (f *fakeAdminBackend) Profile(ctx context.Context, t string) (identity.AccountProfile, error) {
	v, e := f.Resolve(ctx, "web", t)
	return identity.AccountProfile{Principal: v}, e
}
func (f *fakeAdminBackend) AdminAccounts(ctx context.Context, t, after string) (identity.AdminPage, error) {
	return identity.AdminPage{Accounts: []identity.AdminAccount{{ID: "member-id", Username: "member-user", DisplayName: "<script>bad</script>", Role: identity.RoleMember, Revision: 1}, {Username: "admin-user", Role: identity.RoleAdmin}}, Next: "member-user"}, nil
}
func (f *fakeAdminBackend) AdminMemberAction(ctx context.Context, t, id string, rev int64, action, password string) error {
	f.actions++
	return nil
}
func TestAdminWeb(t *testing.T) {
	for _, origin := range []string{"https://directfin.example.test", "http://localhost:8096"} {
		t.Run(origin, func(t *testing.T) {
			f := &fakeAdminBackend{fakeProfileBackend: fakeProfileBackend{fakeBackend: fakeBackend{token: "private-session"}}, role: identity.RoleMember}
			h, e := newHandler(f, origin, true)
			if e != nil {
				t.Fatal(e)
			}
			if e = h.EnableProfile(true, true); e != nil {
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
					t.Fatalf("%s %s: %d want %d", method, path, w.Code, want)
				}
				return w
			}
			call("GET", adminPath, "", nil, 303)
			call("POST", adminActionPath, origin, nil, 401)
			call("GET", adminPath, "", nil, 403, session)
			call("POST", adminActionPath, origin, nil, 403, session)
			w := call("GET", sessionPath, "", nil, 200, session)
			if strings.Contains(w.Body.String(), adminPath) {
				t.Fatal("member admin link")
			}
			f.role = identity.RoleAdmin
			w = call("GET", sessionPath, "", nil, 200, session)
			if !strings.Contains(w.Body.String(), adminPath) {
				t.Fatal("missing admin link")
			}
			w = call("GET", adminPath, "", nil, 200, session)
			if strings.Contains(w.Body.String(), "<script>bad</script>") || strings.Contains(w.Body.String(), session.Value) || !strings.Contains(w.Body.String(), "Protected administrator account") || !strings.Contains(w.Body.String(), "member-user") {
				t.Fatal("unsafe account directory")
			}
			for _, part := range []string{`class="admin-grid"`, `data-confirm="Disable account member-user`, `data-confirm="Revoke all Directfin sessions for member-user`, `data-reveal="reset-member-id"`, `data-copy="reset-member-id"`, `aria-label="Account pages"`} {
				if !strings.Contains(w.Body.String(), part) {
					t.Fatalf("missing administration control %q", part)
				}
			}
			if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") || strings.Contains(w.Header().Get("Content-Security-Policy"), "unsafe-inline") {
				t.Fatal("unsafe administration script policy")
			}
			if w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Referrer-Policy") != "same-origin" {
				t.Fatal("missing header protection")
			}
			var nonce *http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == h.cookieName(csrfCookie) {
					nonce = c
				}
			}
			if nonce == nil {
				t.Fatal("missing CSRF")
			}
			v := url.Values{"csrf": {nonce.Value}, "id": {"member-id"}, "revision": {"1"}, "action": {"reset"}, "password": {"replacement password"}, "confirm": {"different password"}}
			call("GET", adminActionPath, "", nil, 405, session)
			call("POST", adminActionPath, "https://evil.test", v, 403, session, nonce)
			call("POST", adminActionPath, origin, v, 403, session)
			call("POST", adminActionPath, origin, v, 400, session, nonce)
			if f.actions != 0 {
				t.Fatal("invalid action reached backend")
			}
			v.Set("confirm", "replacement password")
			w = call("POST", adminActionPath, origin, v, 303, session, nonce)
			if f.actions != 1 || w.Header().Get("Location") != adminPath+"?updated=1" || strings.Contains(w.Body.String(), "replacement password") {
				t.Fatal("wrong action response")
			}
			f.role = identity.RoleMember
			call("POST", adminActionPath, origin, v, 403, session, nonce)
			if f.actions != 1 {
				t.Fatal("demoted administrator reached backend")
			}
		})
	}
}
