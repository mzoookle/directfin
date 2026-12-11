package webauth

import (
	"context"
	"directfin/internal/identity"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupWeb(t *testing.T) {
	const origin = "https://directfin.example.test"
	const secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := identity.OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := identity.NewService(db)
	h, err := New(svc, origin)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, from string, form url.Values, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", from)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d", method, path, w.Code, want)
		}
		if w.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), "test password 123") {
			t.Fatal("setup response leaked or cacheable")
		}
		return w
	}
	call("GET", setupPath, "", nil, nil, 404)
	if err := h.EnableSetup(svc, secret); err != nil {
		t.Fatal(err)
	}
	w := call("GET", loginPath, "", nil, nil, 303)
	if w.Header().Get("Location") != setupPath {
		t.Fatal("missing setup redirect")
	}
	w = call("GET", setupPath, "", nil, nil, 200)
	if !strings.Contains(w.Body.String(), "Welcome to Directfin") || w.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("missing welcome form")
	}
	var csrf *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == csrfCookie {
			csrf = c
		}
	}
	if csrf == nil {
		t.Fatal("missing CSRF cookie")
	}
	form := url.Values{"csrf": {csrf.Value}, "token": {secret}, "username": {"admin"}, "password": {"test password 123"}, "confirm": {"test password 123"}}
	call("POST", setupPath, "https://evil.example.test", form, csrf, 403)
	call("POST", setupPath, origin, form, nil, 403)
	form.Set("token", strings.Repeat("f", 64))
	call("POST", setupPath, origin, form, csrf, 401)
	form.Set("token", secret)
	form.Set("confirm", "mismatch")
	call("POST", setupPath, origin, form, csrf, 400)
	form.Set("confirm", "test password 123")
	form.Add("username", "other")
	call("POST", setupPath, origin, form, csrf, 400)
	form.Set("username", "admin")
	w = call("POST", setupPath, origin, form, csrf, 303)
	if w.Header().Get("Location") != loginPath {
		t.Fatal("wrong completion redirect")
	}
	call("GET", setupPath, "", nil, nil, 404)
	call("POST", setupPath, origin, form, csrf, 404)
	call("GET", loginPath, "", nil, nil, 200)
	p, _, err := svc.Login(context.Background(), "web", "admin", "test password 123")
	if err != nil || p.Role != identity.RoleAdmin {
		t.Fatal("created account cannot sign in", err)
	}
}
