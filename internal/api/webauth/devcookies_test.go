package webauth

import (
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestHTTPDevelopmentLogin(t *testing.T) {
	const origin = "http://127.0.0.1:18096"
	backend := &fakeBackend{}
	h, err := newHandler(backend, origin, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = newHandler(backend, origin, false); err == nil {
		t.Fatal("HTTP enabled by default")
	}
	call := func(method, path, from string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if from != "" {
			r.Header.Set("Origin", from)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	find := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range w.Result().Cookies() {
			if c.Name == name {
				if c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
					t.Fatal("incorrect dev cookie")
				}
				return c
			}
		}
		t.Fatalf("missing cookie %s", name)
		return nil
	}
	w := call("GET", loginPath, "", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("HTTP login page must preserve same-origin form POST Origin")
	}
	nonce := find(w, "directfin-dev-csrf")
	form := url.Values{"username": {"alice"}, "password": {"a test password"}, "csrf": {nonce.Value}}
	if w = call("POST", loginPath, "http://evil.test", form, nonce); w.Code != 403 {
		t.Fatal("cross-origin login accepted")
	}
	if w = call("POST", loginPath, "null", form, nonce); w.Code != 403 {
		t.Fatal("null Origin accepted")
	}
	w = call("POST", loginPath, origin, form, nonce)
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	session := find(w, "directfin-dev-session")
	if w = call("GET", sessionPath, "", nil, session); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("account page must preserve same-origin logout POST Origin")
	}
	fresh := find(w, "directfin-dev-csrf")
	secure, err := newHandler(backend, "https://directfin.example.test", true)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://directfin.example.test"+sessionPath, nil)
	r.AddCookie(session)
	if _, err = secure.ResolveRequest(r); !errors.Is(err, identity.ErrUnauthorized) {
		t.Fatal("HTTPS accepted dev cookie name")
	}
	sw := httptest.NewRecorder()
	secure.cookie(sw, sessionCookie, session.Value, identity.WebSessionTTL)
	sc := sw.Result().Cookies()[0]
	if sc.Name != sessionCookie || !sc.Secure {
		t.Fatal("opt-in downgraded HTTPS cookies")
	}
	w = call("POST", logoutPath, origin, url.Values{"csrf": {fresh.Value}}, session, fresh)
	if w.Code != 303 || find(w, "directfin-dev-session").MaxAge >= 0 || backend.logouts != 1 {
		t.Fatal("logout failed")
	}
}

func TestHTTPDevelopmentOIDCTransaction(t *testing.T) {
	const origin = "http://127.0.0.1:18096"
	f := newOIDCFlow(origin, "https://idp.example.test", &fakeOIDCProvider{})
	nonce := strings.Repeat("a", 64)
	r := httptest.NewRequest("POST", origin+oidcStartPath, strings.NewReader(url.Values{"csrf": {nonce}}.Encode()))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "directfin-dev-csrf", Value: nonce})
	w := httptest.NewRecorder()
	f.Start(w, r)
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	c := w.Result().Cookies()[0]
	if c.Name != "directfin-dev-oidc" || c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Domain != "" || c.Path != "/" {
		t.Fatal("invalid transaction cookie")
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	callback := origin + oidcCallbackPath + "?state=" + url.QueryEscape(loc.Query().Get("state")) + "&code=good"
	r = httptest.NewRequest("GET", callback, nil)
	r.AddCookie(c)
	w = httptest.NewRecorder()
	id, err := f.Callback(w, r)
	if err != nil || id.Subject != "opaque-subject" {
		t.Fatal(err)
	}
	cleared := w.Result().Cookies()[0]
	if cleared.Name != c.Name || cleared.Secure || cleared.MaxAge >= 0 {
		t.Fatal("transaction cookie not cleared")
	}
	if _, err = f.Callback(httptest.NewRecorder(), r); !errors.Is(err, ErrOIDCRejected) {
		t.Fatal("callback replay accepted")
	}
}
