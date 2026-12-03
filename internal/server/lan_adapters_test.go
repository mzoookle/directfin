package server

import (
	"context"
	"directfin/internal/api/dlna"
	"directfin/internal/config"
	"directfin/internal/library"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLANAdaptersRouting(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, Plex: true, Web: true, Cast: true, CastBase: "https://media.example.test", Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), PlexToken: strings.Repeat("b", 32), ServerID: "directfin"}
	s := &library.Store{}
	s.Store(&library.Index{Items: map[string]*library.Item{}})
	m := newMonitor(c, s)
	for _, tc := range []struct {
		path   string
		status int
		login  bool
	}{{"/System/Info/Public", 200, false}, {"/emby/System/Info/Public", 200, false}, {"/plex/identity", 200, false}, {"/browse/", 401, false}, {"/browse/", 200, true}, {"/dlna/device.xml", 404, false}} {
		r := httptest.NewRequest("GET", tc.path, nil)
		if tc.login {
			r.SetBasicAuth(c.Username, c.Password)
		}
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: got %d want %d: %s", tc.path, w.Code, tc.status, w.Body.String())
		}
	}
	_, n, _ := net.ParseCIDR("192.168.1.0/24")
	d := &dlna.Adapter{Store: s, Base: "http://192.168.1.1:8200", UUID: "example", Networks: []*net.IPNet{n}}
	r := httptest.NewRequest("GET", "/dlna/device.xml", nil)
	r.RemoteAddr = "192.168.1.2:1234"
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), dlnaContextKey{}, d)))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	c.Web = false
	c.Cast = false
	m = newMonitor(c, s)
	w = httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/browse/", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
