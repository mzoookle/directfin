package subsonic

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleCORS(t *testing.T) {
	const allowed = "https://arvio.example.net"
	for _, tc := range []struct {
		name, configured, origin, method string
		allow, handled                   bool
	}{
		{"allowed GET", allowed, allowed, http.MethodGet, true, false},
		{"allowed HEAD", allowed, allowed, http.MethodHead, true, false},
		{"allowed POST", allowed, allowed, http.MethodPost, true, false},
		{"allowed preflight", allowed, allowed, http.MethodOptions, true, true},
		{"wrong origin", allowed, "https://evil.example.net", http.MethodGet, false, false},
		{"wrong preflight", allowed, "https://evil.example.net", http.MethodOptions, false, false},
		{"lookalike origin", allowed, allowed + ".evil.example.net", http.MethodGet, false, false},
		{"native client", allowed, "", http.MethodGet, false, false},
		{"opaque origin", allowed, "null", http.MethodGet, false, false},
		{"unset", "", allowed, http.MethodGet, false, false},
		{"unset preflight", "", allowed, http.MethodOptions, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/rest/stream", nil)
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			w.Header().Add("Vary", "Accept-Encoding")
			if got := handleCORS(w, r, tc.configured); got != tc.handled {
				t.Fatalf("handled=%v, want %v", got, tc.handled)
			}
			h := w.Header()
			want := ""
			if tc.allow {
				want = allowed
			}
			if got := h.Get("Access-Control-Allow-Origin"); got != want {
				t.Fatalf("origin=%q, want %q", got, want)
			}
			if tc.configured != "" && !strings.Contains(strings.Join(h.Values("Vary"), ","), "Origin") {
				t.Fatal("missing Vary: Origin")
			}
			if !strings.Contains(strings.Join(h.Values("Vary"), ","), "Accept-Encoding") {
				t.Fatal("existing Vary lost")
			}
			if tc.allow {
				if !strings.Contains(h.Get("Access-Control-Allow-Headers"), "Range") || !strings.Contains(h.Get("Access-Control-Expose-Headers"), "Content-Range") {
					t.Fatal("missing range support")
				}
				if !strings.Contains(h.Get("Access-Control-Allow-Methods"), tc.method) {
					t.Fatal("missing allowed method")
				}
			}
			if h.Get("Access-Control-Allow-Credentials") != "" {
				t.Fatal("unexpected cookie credential permission")
			}
			if tc.handled && (w.Code != http.StatusNoContent || w.Body.Len() != 0) {
				t.Fatalf("bad preflight: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
