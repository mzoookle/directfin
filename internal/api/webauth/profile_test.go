package webauth

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type fakeProfileBackend struct {
	fakeBackend
	set     bool
	changes int
}

func (f *fakeProfileBackend) Profile(ctx context.Context, token string) (identity.AccountProfile, error) {
	p, e := f.Resolve(ctx, "web", token)
	return identity.AccountProfile{Principal: p, PasswordSet: f.set}, e
}
func (f *fakeProfileBackend) ChangeMediaPassword(ctx context.Context, token, current, next string) error {
	if _, e := f.Profile(ctx, token); e != nil {
		return e
	}
	if f.set && current != "old test password" {
		return identity.ErrUnauthorized
	}
	if len(next) < 12 {
		return identity.ErrInvalid
	}
	f.changes++
	f.set = true
	f.token = ""
	return nil
}
func TestProfileWeb(t *testing.T) {
	for _, origin := range []string{"https://directfin.example.test", "http://localhost:8096"} {
		t.Run(origin, func(t *testing.T) {
			f := &fakeProfileBackend{fakeBackend: fakeBackend{token: "private-session"}}
			h, e := newHandler(f, origin, true)
			if e != nil {
				t.Fatal(e)
			}
			if e = h.EnableProfile(true, false); e != nil {
				t.Fatal(e)
			}
			sess := &http.Cookie{Name: h.cookieName(sessionCookie), Value: f.token}
			call := func(method, path, requestOrigin string, v url.Values, want int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, origin+path, strings.NewReader(v.Encode()))
				r.Host = "untrusted.example.test"
				r.Header.Set("X-Forwarded-Host", "untrusted.example.test")
				r.Header.Set("Origin", requestOrigin)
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
			call("GET", sessionPath, "", nil, 303)
			call("POST", passwordPath, origin, nil, 401)
			call("GET", passwordPath, "", nil, 405, sess)
			w := call("GET", sessionPath, "", nil, 200, sess)
			var nonce *http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == h.cookieName(csrfCookie) {
					nonce = c
				}
			}
			if nonce == nil {
				t.Fatal("missing CSRF")
			}
			body := w.Body.String()
			if strings.Count(body, "Copy server URL") != 1 || strings.Contains(body, `data-copy="connection-`) {
				t.Fatal("expected one shared server URL copy control")
			}
			if !strings.Contains(body, `id="account-server-url" value="`+origin+`"`) || !strings.Contains(body, `data-copy="account-server-url"`) {
				t.Fatal("missing configured base server URL or copy control")
			}
			for _, s := range []string{"alice", origin + "/jellyfin", "Emby · Disabled", "No media password is configured"} {
				if !strings.Contains(body, s) {
					t.Fatalf("missing %q", s)
				}
			}
			for _, part := range []string{`class="profile-grid"`, `aria-controls="new-password"`, `data-confirm="Save the new media password`, `id="copy-status"`} {
				if !strings.Contains(body, part) {
					t.Fatalf("missing profile control %q", part)
				}
			}
			for _, s := range []string{"untrusted.example.test", "private-session", origin + "/emby", `name="current"`} {
				if strings.Contains(body, s) {
					t.Fatalf("unexpected %q", s)
				}
			}
			if w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Referrer-Policy") != "same-origin" {
				t.Fatal("profile header protection")
			}
			v := url.Values{"csrf": {nonce.Value}, "password": {"new private password"}, "confirm": {"new private password"}}
			call("POST", passwordPath, "https://evil.test", v, 403, sess, nonce)
			call("POST", passwordPath, origin, v, 403, sess)
			v.Set("confirm", "wrong confirmation")
			call("POST", passwordPath, origin, v, 400, sess, nonce)
			if f.changes != 0 {
				t.Fatal("invalid form changed password")
			}
			v.Set("confirm", "new private password")
			f.set = true
			v.Set("current", "wrong old password")
			w = call("POST", passwordPath, origin, v, 401, sess, nonce)
			if strings.Contains(w.Body.String(), "new private password") || strings.Contains(w.Body.String(), "wrong old password") {
				t.Fatal("password reflected")
			}
			v.Set("current", "old test password")
			w = call("POST", passwordPath, origin, v, 303, sess, nonce)
			if f.changes != 1 || w.Header().Get("Location") != loginPath {
				t.Fatal("change did not sign out")
			}
			for _, c := range w.Result().Cookies() {
				if c.Name == h.cookieName(sessionCookie) && c.MaxAge >= 0 {
					t.Fatal("session cookie not cleared")
				}
			}
			call("GET", sessionPath, "", nil, 303, sess)
			f.err = errors.New("private database error")
			w = call("GET", sessionPath, "", nil, 503, sess)
			if strings.Contains(w.Body.String(), "private database error") {
				t.Fatal("database error leaked")
			}
		})
	}
}
