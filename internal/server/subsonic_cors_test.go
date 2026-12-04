package server

import (
	"directfin/internal/config"
	"directfin/internal/library"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubsonicCORSRouting(t *testing.T) {
	const origin = "https://arvio.example.net"
	for _, tc := range []struct {
		name, configured, requestOrigin, method string
		status                                  int
		allow                                   bool
	}{
		{"authenticated endpoint still requires login", origin, origin, http.MethodGet, 200, true},
		{"preflight", origin, origin, http.MethodOptions, 204, true},
		{"wrong origin", origin, "https://other.example.net", http.MethodGet, 200, false},
		{"wrong preflight", origin, "https://other.example.net", http.MethodOptions, 405, false},
		{"no configured origin", "", origin, http.MethodGet, 200, false},
		{"native request", origin, "", http.MethodGet, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Config{Subsonic: true, WebOrigin: tc.configured, Username: "media", Password: "test-password"}
			monitor := newMonitor(c, &library.Store{})
			r := httptest.NewRequest(tc.method, "/rest/ping?f=json", nil)
			r.Header.Set("Origin", tc.requestOrigin)
			if tc.method == http.MethodOptions {
				r.Header.Set("Access-Control-Request-Method", "GET")
				r.Header.Set("Access-Control-Request-Headers", "range")
			}
			w := httptest.NewRecorder()
			monitor.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d", w.Code, tc.status)
			}
			want := ""
			if tc.allow {
				want = origin
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
				t.Fatalf("origin %q, want %q", got, want)
			}
			if tc.method == http.MethodGet && !strings.Contains(w.Body.String(), `"code":40`) {
				t.Fatal("authentication unexpectedly bypassed")
			}
		})
	}
}
