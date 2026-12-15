package invidious

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const metadataTestOrigin = "https://arvio.example.test"

func TestMetadataCORSConfig(t *testing.T) {
	for _, raw := range []string{"*", "null", "http://arvio.example.test", "https://*.example.test", "https://a.test/", "https://a.test?", "https://a.test#", "https://user@a.test", "https://a.test:443", "https://a.test:65536", "https://a.test,", "https://a.test:abc"} {
		if _, err := parseMetadataCORSOrigins(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"", metadataTestOrigin, metadataTestOrigin + ", https://other.example.test:8443"} {
		if _, err := parseMetadataCORSOrigins(raw); err != nil {
			t.Errorf("rejected %q: %v", raw, err)
		}
	}
	c, enabled, err := Load(func(k string) string {
		switch k {
		case "DIRECTFIN_API_INVIDIOUS":
			return "true"
		case metadataCORSEnv:
			return metadataTestOrigin
		default:
			return ""
		}
	})
	if err != nil || !enabled || c.CORSAllowedOrigins != metadataTestOrigin {
		t.Fatal("CORS environment not loaded", err)
	}
}

func TestMetadataCORSGate(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		t.Error("preflight/stats must not contact upstream")
	}))
	defer upstream.Close()
	const key = "0123456789abcdefghijklmnopqrstuvwxyz"
	a, err := New(Config{Upstream: upstream.URL, Key: key, CORSAllowedOrigins: metadataTestOrigin})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, origin, target, headers, apiKey string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if target != "" {
			r.Header.Set("Access-Control-Request-Method", target)
		}
		if headers != "" {
			r.Header.Set("Access-Control-Request-Headers", headers)
		}
		if apiKey != "" {
			r.Header.Set(KeyHeader, apiKey)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/api/v1/stats", "/api/v1/search?q=abc", "/api/v1/videos/abcdefghijk?local=true", "/vi/abcdefghijk/mqdefault.jpg"} {
		w := request("OPTIONS", path, metadataTestOrigin, "GET", "x-directfin-api-key, Accept", "")
		if w.Code != 204 || w.Body.Len() != 0 || w.Header().Get("Access-Control-Allow-Origin") != metadataTestOrigin || w.Header().Get("Access-Control-Allow-Credentials") != "" || !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), KeyHeader) {
			t.Errorf("preflight %s: %d %v", path, w.Code, w.Header())
		}
	}
	for _, tc := range []struct{ path, origin, target, headers string }{
		{"/api/v1/stats", "https://untrusted.test", "GET", KeyHeader},
		{"/api/v1/stats", "", "GET", KeyHeader},
		{"/api/v1/stats", metadataTestOrigin, "POST", KeyHeader},
		{"/api/v1/stats", metadataTestOrigin, "GET", "Authorization"},
		{"/api/v1/stats", metadataTestOrigin, "GET", "X-Directfin-API-Key, Cookie"},
		{"/api/v1/auth/history", metadataTestOrigin, "GET", KeyHeader},
		{"/login", metadataTestOrigin, "POST", KeyHeader},
		{"/videoplayback", metadataTestOrigin, "GET", KeyHeader},
	} {
		w := request("OPTIONS", tc.path, tc.origin, tc.target, tc.headers, "")
		if w.Code < 400 || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("unexpected approved preflight: %+v: %d", tc, w.Code)
		}
	}
	for _, k := range []string{"", "wrong", key} {
		w := request("GET", "/api/v1/stats", metadataTestOrigin, "", "", k)
		want := 401
		if k == key {
			want = 200
		}
		if w.Code != want || w.Header().Get("Access-Control-Allow-Origin") != metadataTestOrigin {
			t.Errorf("GET status %d want %d", w.Code, want)
		}
	}
	if w := request("GET", "/api/v1/stats", "https://untrusted.test", "", "", key); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unexpected CORS grant or native auth regression")
	}
	for _, path := range []string{"/api/manifest/dash/id/abcdefghijk?local=true", "/videoplayback?df=invalid", "/api/v1/captions/abcdefghijk", "/api/v1/sponsorblock/abcdefghijk"} {
		w := request("GET", path, metadataTestOrigin, "", "", "")
		if w.Code < 400 || w.Header().Get("Access-Control-Allow-Origin") != metadataTestOrigin {
			t.Errorf("unauthenticated DASH GET accepted: %s: %d", path, w.Code)
		}
	}
	if upstreamCalls.Load() != 0 {
		t.Fatal("upstream contacted")
	}
	// Disabled is the legacy behavior, including authenticated native GET.
	b, err := New(Config{Upstream: upstream.URL, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("OPTIONS", "/api/v1/stats", nil)
	r.Header.Set("Origin", metadataTestOrigin)
	r.Header.Set("Access-Control-Request-Method", "GET")
	r.Header.Set("Access-Control-Request-Headers", KeyHeader)
	w := httptest.NewRecorder()
	b.ServeHTTP(w, r)
	if w.Code != 401 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS enabled by default")
	}
}

func TestMetadataCORSDASH(t *testing.T) {
	a := &Adapter{corsOrigins: map[string]struct{}{metadataTestOrigin: {}}}
	for _, tc := range []struct {
		path, method, origin, target, headers string
		handled                               bool
		status                                int
		allow                                 bool
	}{
		{"/api/manifest/dash/id/abcdefghijk?local=true", "OPTIONS", metadataTestOrigin, "GET", KeyHeader, true, 204, true},
		{"/api/manifest/dash/id/abcdefghijk?local=true", "GET", metadataTestOrigin, "", "", false, 200, true},
		{"/videoplayback?df=abc_DEF-123", "OPTIONS", metadataTestOrigin, "GET", "Range", true, 204, true},
		{"/videoplayback?df=abc", "OPTIONS", metadataTestOrigin, "HEAD", "Range", true, 204, true},
		{"/videoplayback?df=abc", "GET", metadataTestOrigin, "", "", false, 200, true},
		{"/videoplayback?df=abc", "HEAD", metadataTestOrigin, "", "", false, 200, true},
		{"/videoplayback?df=abc", "OPTIONS", metadataTestOrigin, "GET", KeyHeader, true, 403, false},
		{"/videoplayback?df=abc", "OPTIONS", "https://untrusted.test", "GET", "Range", true, 403, false},
		{"/videoplayback?df=abc", "OPTIONS", metadataTestOrigin, "POST", "Range", true, 403, false},
		{"/videoplayback?df=abc&df=xyz", "OPTIONS", metadataTestOrigin, "GET", "Range", false, 200, false},
		{"/videoplayback?dfl=abc", "OPTIONS", metadataTestOrigin, "GET", "Range", false, 200, false},
		{"/api/v1/auth/history", "OPTIONS", metadataTestOrigin, "GET", KeyHeader, false, 200, false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Origin", tc.origin)
		if tc.target != "" {
			r.Header.Set("Access-Control-Request-Method", tc.target)
		}
		if tc.headers != "" {
			r.Header.Set("Access-Control-Request-Headers", tc.headers)
		}
		w := httptest.NewRecorder()
		handled := a.handleMetadataCORS(w, r)
		if handled != tc.handled || w.Code != tc.status || (w.Header().Get("Access-Control-Allow-Origin") == metadataTestOrigin) != tc.allow || w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("unexpected CORS policy: %+v, handled=%v status=%d headers=%v", tc, handled, w.Code, w.Header())
		}
		if tc.allow && tc.method != "OPTIONS" && strings.HasPrefix(tc.path, "/videoplayback?") && !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "Content-Range") {
			t.Error("missing exposed range header")
		}
	}
}

func TestMetadataCORSCaptionsSponsorBlock(t *testing.T) {
	a := &Adapter{corsOrigins: map[string]struct{}{metadataTestOrigin: {}}}
	for _, path := range []string{"/api/v1/captions/abcdefghijk", "/api/v1/captions/abcdefghijk?label=English", "/api/v1/sponsorblock/abcdefghijk"} {
		for _, method := range []string{"OPTIONS", "GET"} {
			r := httptest.NewRequest(method, path, nil)
			r.Header.Set("Origin", metadataTestOrigin)
			r.Header.Set("Access-Control-Request-Method", "GET")
			r.Header.Set("Access-Control-Request-Headers", KeyHeader)
			w := httptest.NewRecorder()
			handled := a.handleMetadataCORS(w, r)
			if handled != (method == "OPTIONS") || (handled && w.Code != 204) || w.Header().Get("Access-Control-Allow-Origin") != metadataTestOrigin || w.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Errorf("unexpected CORS for %s %s", method, path)
			}
		}
	}
	for _, path := range []string{"/api/v1/captions/short", "/api/v1/sponsorblock/abcdefghijk/extra", "/api/v1/auth/history"} {
		r := httptest.NewRequest("OPTIONS", path, nil)
		r.Header.Set("Origin", metadataTestOrigin)
		r.Header.Set("Access-Control-Request-Method", "GET")
		w := httptest.NewRecorder()
		if a.handleMetadataCORS(w, r) || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("unexpected CORS for %s", path)
		}
	}
}
