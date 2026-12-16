package invidious

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type historyFake struct {
	view   string
	ids    []string
	calls  int
	status int
}

func (f *historyFake) History(_ context.Context, _ GrantSubject, op, id string, _ bool, view string) ([]string, int) {
	f.view = view
	f.calls++
	if f.status != 0 {
		return nil, f.status
	}
	switch op {
	case "list":
		return f.ids, 0
	case "clear":
		f.ids = nil
	case "add":
		f.ids = append([]string{id}, f.ids...)
	case "delete":
		for i, v := range f.ids {
			if v == id {
				f.ids = append(f.ids[:i], f.ids[i+1:]...)
				break
			}
		}
	}
	return nil, 0
}
func TestHistoryCookieAndRoutes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("account route escaped upstream: %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	auth := &fakeAuthorizer{key: "private-key", revision: 1}
	c := Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}
	a, err := NewMultiuser(c, auth)
	if err != nil {
		t.Fatal(err)
	}
	backend := &historyFake{}
	req := func(method, path, key, cookie, origin, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	root := "/api/v1/auth/history"
	req("GET", root, auth.key, "", "", "", 404)
	if err = a.EnableHistory(backend); err != nil {
		t.Fatal(err)
	}
	req("GET", root, auth.key, "", "", "", 401)
	form := url.Values{"email": {"directfin"}, "password": {auth.key}}.Encode()
	req("POST", "/login?type=invidious", "", "", "", form, 401)
	req("POST", "/login?type=invidious", auth.key, "", "https://evil.example", form, 403)
	req("POST", "/login?type=invidious", auth.key, "", "", "email=directfin&password=bad", 401)
	req("POST", "/login?type=invidious", auth.key, "", "", form+"&password=second", 400)
	login := req("POST", "/login?type=invidious", auth.key, "", "", form, 302)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "SID" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || strings.Contains(login.Header().Get("Set-Cookie"), auth.key) {
		t.Fatal("invalid session cookie")
	}
	cookie := "SID=" + cookies[0].Value

	for _, tc := range []struct {
		method, path, marker, view string
		status                     int
	}{
		{"POST", "/abcdefghij3?local=true", "music", "music", 204},
		{"GET", "?page=1&max_results=200&local=true", "music", "music", 200},
		{"DELETE", "/abcdefghij3?local=true", "music", "music", 204},
		{"GET", "", "", "combined", 200},
		{"GET", "", "video", "video", 200},
		{"POST", "/abcdefghij3", "video", "video", 204},
		{"DELETE", "/abcdefghij3", "video", "video", 204},
		{"DELETE", "", "video", "video", 204},
		{"GET", "?view=combined", "music", "combined", 200},
		{"GET", "?view=music", "", "music", 200},
		{"GET", "?view=invalid", "", "", 400},
		{"POST", "/abcdefghij3?view=music", "", "", 400},
		{"DELETE", "?view=video&view=combined", "", "", 400},
		{"DELETE", "", "music,video", "", 400},
	} {
		r := httptest.NewRequest(tc.method, root+tc.path, nil)
		r.Header.Set(KeyHeader, auth.key)
		r.Header.Set("Cookie", cookie)
		if tc.marker != "" {
			r.Header.Set(CatalogHeader, tc.marker)
		}
		backend.view = ""
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != tc.status || backend.view != tc.view {
			t.Fatalf("%+v got %d %q", tc, w.Code, backend.view)
		}
	}

	req("GET", "/api/v1/auth/subscriptions?local=true", auth.key, cookie, "", "", 200)
	req("GET", root, "", cookie, "", "", 401)
	req("GET", root, auth.key, cookie+"; "+cookie, "", "", 401)
	req("GET", root, auth.key, "SID=invalid", "", "", 401)
	req("POST", root+"/abcdefghijk?local=true", auth.key, cookie, "https://evil.example", "", 403)
	req("POST", root+"/abcdefghijk?local=true", auth.key, cookie, "", "", 204)
	req("POST", root+"/abcdefghij2?local=true", auth.key, cookie, "", "", 204)
	w := req("GET", root+"?page=2&max_results=1&local=true", auth.key, cookie, "", "", 200)
	var ids []string
	if json.Unmarshal(w.Body.Bytes(), &ids) != nil || len(ids) != 1 || ids[0] != "abcdefghijk" {
		t.Fatal(w.Body.String())
	}
	req("GET", root+"?page=0", auth.key, cookie, "", "", 400)
	req("GET", root+"?max_results=201", auth.key, cookie, "", "", 400)
	req("GET", root+"?page=1&page=2", auth.key, cookie, "", "", 400)
	req("DELETE", root+"/abcdefghijk?local=true", auth.key, cookie, "", "", 204)
	req("DELETE", root+"?local=true", auth.key, cookie, "", "", 204)
	w = req("GET", root, auth.key, cookie, "", "", 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal(w.Body.String())
	}
	req("POST", "/api/v1/auth/subscriptions/UCabcdefghijklmnopqrstuv", auth.key, cookie, "", "", 501)
	// Native Music Likes and bookmarks have no Invidious account protocol.
	// Unknown account endpoints must fail locally, not become upstream proxies
	// or mutate watch history as an accidental substitute for favorites.
	calls := backend.calls
	for _, path := range []string{"/api/v1/auth/favorites", "/api/v1/auth/likes", "/api/v1/auth/music-library"} {
		req("GET", path, auth.key, "", "", "", 401)
		req("GET", path, auth.key, cookie, "", "", 501)
		req("POST", path, auth.key, cookie, "", "", 501)
		req("DELETE", path, auth.key, cookie, "", "", 501)
	}
	if backend.calls != calls {
		t.Fatal("unsupported music account operation touched history")
	}
	backend.status = 403
	req("GET", root, auth.key, cookie, "", "", 403)
	backend.status = 0
	auth.revision++
	req("GET", root, auth.key, cookie, "", "", 401)
	auth.revision--
	auth.key = "rotated"
	req("GET", root, auth.key, cookie, "", "", 401)
	// Same secret/origin permits a restart, but not another origin or account.
	auth.key = "private-key"
	b, err := NewMultiuser(c, auth)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.EnableHistory(backend); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", root, nil)
	r.Header.Set(KeyHeader, auth.key)
	r.Header.Set("Cookie", cookie)
	w = httptest.NewRecorder()
	b.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	subject := GrantSubject{UserID: strings.Repeat("b", 32), Revision: 1, Digest: sha256.Sum256([]byte(auth.key))}
	if b.validHistorySession(r, subject) {
		t.Fatal("cross-account cookie")
	}
	c.PublicURL = "https://other.example"
	b, err = NewMultiuser(c, auth)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.EnableHistory(backend); err != nil {
		t.Fatal(err)
	}
	if b.validHistorySession(r, GrantSubject{UserID: strings.Repeat("a", 32), Revision: 1, Digest: sha256.Sum256([]byte(auth.key))}) {
		t.Fatal("cross-origin cookie")
	}
}
func TestHistoryDisabledAndPreview(t *testing.T) {
	a, err := New(Config{Upstream: "https://invidious.example", PublicURL: "https://directfin.example", Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	if a.EnableHistory(&historyFake{}) == nil {
		t.Fatal("preview history enabled")
	}
}

func TestHistoryHTTPTestingOverride(t *testing.T) {
	for _, tc := range []struct {
		name, origin           string
		allow, enabled, secure bool
	}{
		{"http-default", "http://directfin.example", false, false, false},
		{"http-override", "http://directfin.example", true, true, false},
		{"https-default", "https://directfin.example", false, true, true},
		{"https-override", "https://directfin.example", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := &fakeAuthorizer{key: "private-key", revision: 1}
			a, err := NewMultiuser(Config{Upstream: "https://invidious.example", PublicURL: tc.origin, AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
			if err != nil {
				t.Fatal(err)
			}
			err = a.EnableHistory(&historyFake{}, tc.allow)
			if (err == nil) != tc.enabled {
				t.Fatalf("enable history: %v", err)
			}
			if !tc.enabled {
				return
			}
			form := url.Values{"email": {"directfin"}, "password": {auth.key}}.Encode()
			r := httptest.NewRequest(http.MethodPost, tc.origin+"/login?type=invidious", strings.NewReader(form))
			r.Header.Set(KeyHeader, auth.key)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			a.ServeHTTP(w, r)
			cookies := w.Result().Cookies()
			if w.Code != 302 || len(cookies) != 1 || cookies[0].Secure != tc.secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
				t.Fatalf("login: %d, unexpected cookie attributes", w.Code)
			}
			r = httptest.NewRequest(http.MethodGet, tc.origin+"/api/v1/auth/history", nil)
			r.Header.Set(KeyHeader, auth.key)
			r.AddCookie(cookies[0])
			w = httptest.NewRecorder()
			a.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("history: %d", w.Code)
			}
		})
	}
}
