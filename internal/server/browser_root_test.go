package server

import (
	"directfin/internal/config"
	"directfin/internal/library"
	"net/http/httptest"
	"testing"
)

func TestBrowserRootRequest(t *testing.T) {
	for _, c := range []struct {
		method, path, accept string
		want                 bool
	}{
		{"GET", "/", "text/html,application/xhtml+xml,*/*;q=0.8", true},
		{"HEAD", "/", "text/html", true},
		{"GET", "/", "application/json", false},
		{"GET", "/", "*/*", false},
		{"GET", "/", "", false},
		{"GET", "/", "text/html;q=0", false},
		{"GET", "/?api_key=test", "text/html", false},
		{"POST", "/", "text/html", false},
		{"GET", "/System/Info/Public", "text/html", false},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		r.Header.Set("Accept", c.accept)
		if got := browserRootRequest(r); got != c.want {
			t.Errorf("%+v got %v", c, got)
		}
	}
}

func TestBrowserRootRedirect(t *testing.T) {
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}})
	for _, enabled := range []bool{true, false} {
		c := config.Config{Web: enabled, Jellyfin: true, Username: "media", Password: "test password", TokenSecret: "test-secret", ServerID: "directfin"}
		h := newMonitor(c, store)
		for _, accept := range []string{"text/html", "application/json"} {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Accept", accept)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if (w.Code == 303 && w.Header().Get("Location") == "/browse/") != (enabled && accept == "text/html") {
				t.Fatalf("unexpected root response %d, Web=%v, Accept=%s", w.Code, enabled, accept)
			}
		}
		r := httptest.NewRequest("GET", "/System/Info/Public", nil)
		r.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("API discovery changed", w.Code)
		}
	}
}
