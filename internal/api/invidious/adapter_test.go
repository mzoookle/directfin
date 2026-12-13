package invidious

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const testKey = "0123456789abcdefghijklmnopqrstuvwxyz"

func TestPreview(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credential leaked")
		}
		switch r.URL.Path {
		case "/api/v1/search":
			if r.URL.Query().Get("q") != "abc" {
				t.Error("query lost")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`[{"title":"test","adaptiveFormats":[{"url":"secret"}]}]`))
		case "/api/v1/popular":
			http.Redirect(w, r, "/login", 302)
		case "/api/v1/trending":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("login"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	a, err := New(Config{Upstream: upstream.URL, Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	req := func(method, path, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		r.Header.Set("Authorization", "secret")
		r.Header.Set("Cookie", "secret=1")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		method, path, key string
		status            int
	}{
		{"GET", "/api/v1/stats", "", 401}, {"GET", "/api/v1/stats", "bad", 401}, {"GET", "/api/v1/stats", testKey, 200}, {"POST", "/api/v1/search", testKey, 405}, {"GET", "/api/v1/auth/history", testKey, 404}, {"GET", "/videoplayback", testKey, 404}, {"GET", "/api/v1/search?q=abc", testKey, 200}, {"GET", "/api/v1/popular", testKey, 502}, {"GET", "/api/v1/trending", testKey, 502},
	} {
		w := req(tc.method, tc.path, tc.key)
		if w.Code != tc.status {
			t.Errorf("%s: got %d want %d", tc.path, w.Code, tc.status)
		}
		if strings.Contains(w.Body.String(), "secret") {
			t.Error("response leaked stream")
		}
		if w.Header().Get("Location") != "" {
			t.Error("redirect leaked")
		}
	}
	if calls.Load() != 3 {
		t.Errorf("upstream calls %d", calls.Load())
	}
}
func TestConfig(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if _, enabled, err := Load(get); enabled || err != nil {
		t.Fatal("enabled by default")
	}
	env["DIRECTFIN_API_INVIDIOUS"] = "true"
	c, enabled, err := Load(get)
	if err != nil || !enabled || c.Listen != "127.0.0.1:8098" {
		t.Fatal(c.Listen, enabled, err)
	}
	if _, err := New(Config{Upstream: "https://example.org", Key: "short"}); err == nil {
		t.Fatal("accepted short key")
	}
	if _, err := New(Config{Upstream: "https://example.org/path", Key: testKey}); err == nil {
		t.Fatal("accepted path")
	}
}
