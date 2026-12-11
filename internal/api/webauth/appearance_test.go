package webauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLibraryLandingAndBranding(t *testing.T) {
	const origin = "https://directfin.example.test"
	h, err := newHandler(&fakeBackend{}, origin)
	if err != nil {
		t.Fatal(err)
	}
	h.EnableLibraryLanding()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", origin+loginPath, nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "/browse/logo.svg") || !strings.Contains(w.Body.String(), "/browse/auth/style.css") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "style-src 'self'; img-src 'self'") {
		t.Fatal("branded login missing")
	}
	var csrf *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == csrfCookie {
			csrf = c
		}
	}
	if csrf == nil {
		t.Fatal("missing csrf")
	}
	form := url.Values{"username": {"alice"}, "password": {"a test password"}, "csrf": {csrf.Value}}
	r := httptest.NewRequest("POST", origin+loginPath, strings.NewReader(form.Encode()))
	r.AddCookie(csrf)
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 303 || w.Header().Get("Location") != "/browse/" {
		t.Fatal("wrong live login landing")
	}
	var session *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			session = c
		}
	}
	if session == nil {
		t.Fatal("missing session")
	}
	r = httptest.NewRequest("GET", origin+sessionPath, nil)
	r.AddCookie(session)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Continue to library") || !strings.Contains(w.Body.String(), "Sign out") {
		t.Fatal("account page missing controls")
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", origin+"/browse/auth/style.css", nil))
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") || !strings.Contains(w.Body.String(), ".auth-card") {
		t.Fatal("stylesheet unavailable")
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", origin+"/browse/auth/style.css", nil))
	if w.Code != 405 {
		t.Fatal("non-read stylesheet request accepted")
	}
}
