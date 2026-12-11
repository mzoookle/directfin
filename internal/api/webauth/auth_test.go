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

type fakeBackend struct {
	token           string
	logins, logouts int
	err             error
}

func (f *fakeBackend) Login(_ context.Context, protocol, user, password string) (identity.Principal, string, error) {
	f.logins++
	if f.err != nil {
		return identity.Principal{}, "", f.err
	}
	if protocol != "web" || user != "alice" || password != "a test password" {
		return identity.Principal{}, "", identity.ErrUnauthorized
	}
	f.token = "private-test-session-token"
	return identity.Principal{Username: "alice"}, f.token, nil
}
func (f *fakeBackend) Resolve(_ context.Context, protocol, token string) (identity.Principal, error) {
	if f.err != nil {
		return identity.Principal{}, f.err
	}
	if protocol != "web" || token == "" || token != f.token {
		return identity.Principal{}, identity.ErrUnauthorized
	}
	return identity.Principal{Username: "alice"}, nil
}
func (f *fakeBackend) Logout(_ context.Context, protocol, token string) error {
	if protocol != "web" || token != f.token {
		return identity.ErrUnauthorized
	}
	f.logouts++
	f.token = ""
	return nil
}
func TestBrowserAuthentication(t *testing.T) {
	const origin = "https://directfin.example.test"
	f := &fakeBackend{}
	h, err := newHandler(f, origin)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://directfin.example.test", "https://directfin.example.test/path", "https://user:password@directfin.example.test", "https://directfin.example.test?x=y", "https://*.example.test"} {
		if _, err := newHandler(f, bad); err == nil {
			t.Fatal("accepted invalid origin")
		}
	}
	call := func(method, path, requestOrigin string, form url.Values, cookies []*http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s status %d want %d", method, path, w.Code, want)
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("cache protection missing")
		}
		return w
	}
	find := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range w.Result().Cookies() {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("missing cookie %s", name)
		return nil
	}
	checkCookie := func(c *http.Cookie) {
		t.Helper()
		if !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" || c.SameSite != http.SameSiteLaxMode || c.MaxAge != int(identity.WebSessionTTL.Seconds()) {
			t.Fatal("insecure cookie")
		}
	}
	call("GET", sessionPath, "", nil, nil, 303)
	w := call("GET", loginPath, "", nil, nil, 200)
	if w.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("login page must preserve same-origin form POST Origin")
	}
	nonce := find(w, csrfCookie)
	checkCookie(nonce)
	if !strings.Contains(w.Body.String(), nonce.Value) {
		t.Fatal("missing form nonce")
	}
	form := url.Values{"username": {"alice"}, "password": {"a test password"}, "csrf": {nonce.Value}}
	call("POST", loginPath, "", form, []*http.Cookie{nonce}, 403)
	call("POST", loginPath, "https://evil.example.test", form, []*http.Cookie{nonce}, 403)
	call("POST", loginPath, origin, form, nil, 403)
	call("POST", loginPath, origin, form, []*http.Cookie{nonce, nonce}, 403)
	if f.logins != 0 {
		t.Fatal("CSRF reached login")
	}
	form.Set("password", "wrong password")
	w = call("POST", loginPath, origin, form, []*http.Cookie{nonce}, 401)
	if strings.Contains(w.Body.String(), "wrong password") {
		t.Fatal("password leaked")
	}
	form.Set("password", "a test password")
	w = call("POST", loginPath, origin, form, []*http.Cookie{nonce}, 303)
	session := find(w, sessionCookie)
	checkCookie(session)
	if find(w, csrfCookie).MaxAge >= 0 || strings.Contains(w.Body.String(), session.Value) || w.Header().Get("Location") != sessionPath {
		t.Fatal("login response leaked session or failed nonce rotation")
	}
	r := httptest.NewRequest("GET", origin+sessionPath+"?api_key="+session.Value, nil)
	r.Header.Set("Authorization", "Bearer "+session.Value)
	r.Header.Set("X-Emby-Token", session.Value)
	if _, err := h.ResolveRequest(r); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("accepted non-cookie credential")
	}
	w = call("GET", sessionPath, "", nil, []*http.Cookie{session}, 200)
	fresh := find(w, csrfCookie)
	if fresh.Value == nonce.Value || !strings.Contains(w.Body.String(), "alice") || strings.Contains(w.Body.String(), session.Value) {
		t.Fatal("incorrect signed-in page")
	}
	call("GET", logoutPath, "", nil, []*http.Cookie{session}, 405)
	call("POST", logoutPath, origin, url.Values{"csrf": {"invalid"}}, []*http.Cookie{session, fresh}, 403)
	if f.logouts != 0 {
		t.Fatal("CSRF reached logout")
	}
	f.err = errors.New("private driver detail")
	w = call("GET", sessionPath, "", nil, []*http.Cookie{session}, 503)
	if strings.Contains(w.Body.String(), "private driver detail") {
		t.Fatal("driver error leaked")
	}
	f.err = nil
	w = call("POST", logoutPath, origin, url.Values{"csrf": {fresh.Value}}, []*http.Cookie{session, fresh}, 303)
	if f.logouts != 1 || find(w, sessionCookie).MaxAge >= 0 {
		t.Fatal("logout failed")
	}
	call("GET", sessionPath, "", nil, []*http.Cookie{session}, 303)
}
