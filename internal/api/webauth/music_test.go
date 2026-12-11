package webauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type fakeMusicCredentials struct {
	password, key bool
	changes       int
}

func (f *fakeMusicCredentials) Configured(context.Context, string) (bool, error) {
	return f.password, nil
}
func (f *fakeMusicCredentials) APIKeyConfigured(context.Context, string) (bool, error) {
	return f.key, nil
}
func (f *fakeMusicCredentials) Rotate(context.Context, string) (string, error) {
	f.password = true
	f.changes++
	return "private-app-password", nil
}
func (f *fakeMusicCredentials) RotateAPIKey(context.Context, string) (string, error) {
	f.key = true
	f.changes++
	return "private-api-key", nil
}
func (f *fakeMusicCredentials) Revoke(context.Context, string) error {
	f.password = false
	f.changes++
	return nil
}
func (f *fakeMusicCredentials) RevokeAPIKey(context.Context, string) error {
	f.key = false
	f.changes++
	return nil
}
func TestMusicCredentialWeb(t *testing.T) {
	for _, origin := range []string{"https://directfin.example.test", "http://localhost:8096"} {
		t.Run(origin, func(t *testing.T) {
			h, e := newHandler(&fakeProfileBackend{fakeBackend: fakeBackend{token: "test-session"}}, origin, true)
			if e != nil {
				t.Fatal(e)
			}
			if e = h.EnableProfile(true, true); e != nil {
				t.Fatal(e)
			}
			f := &fakeMusicCredentials{}
			sess := &http.Cookie{Name: h.cookieName(sessionCookie), Value: "test-session"}
			call := func(method, path, requestOrigin string, form url.Values, want int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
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
			call("GET", musicPath, "", nil, 404, sess)
			h.music = f
			call("GET", musicPath, "", nil, 303)
			call("POST", musicPath, origin, nil, 401)
			w := call("GET", sessionPath, "", nil, 200, sess)
			if !strings.Contains(w.Body.String(), "Manage music credentials") {
				t.Fatal("missing profile link")
			}
			nonce := func(w *httptest.ResponseRecorder) *http.Cookie {
				t.Helper()
				for _, c := range w.Result().Cookies() {
					if c.Name == h.cookieName(csrfCookie) && c.MaxAge > 0 {
						return c
					}
				}
				t.Fatal("missing CSRF cookie")
				return nil
			}
			csrf := nonce(w)
			form := url.Values{"csrf": {csrf.Value}, "action": {"rotate-password"}}
			call("POST", musicPath, "https://evil.example.test", form, 403, sess, csrf)
			call("POST", musicPath, origin, form, 403, sess)
			if f.changes != 0 {
				t.Fatal("CSRF mutated credentials")
			}
			w = call("POST", musicPath, origin, form, 200, sess, csrf)
			if !strings.Contains(w.Body.String(), "private-app-password") || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("missing one-time secret or no-store")
			}
			fresh := nonce(w)
			if fresh.Value == csrf.Value {
				t.Fatal("nonce not rotated")
			}
			call("POST", musicPath, origin, form, 403, sess, fresh)
			w = call("GET", musicPath, "", nil, 200, sess, fresh)
			if strings.Contains(w.Body.String(), "private-app-password") {
				t.Fatal("secret redisplayed")
			}
			form.Set("csrf", fresh.Value)
			form.Set("action", "rotate-key")
			w = call("POST", musicPath, origin, form, 200, sess, fresh)
			if !strings.Contains(w.Body.String(), "private-api-key") {
				t.Fatal("key missing")
			}
			fresh = nonce(w)
			form.Set("csrf", fresh.Value)
			form.Set("action", "revoke-password")
			call("POST", musicPath, origin, form, 303, sess, fresh)
			if f.password || !f.key {
				t.Fatal("independent revocation failed")
			}
		})
	}
}
