package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuditResponseHeadersAndSharedThrottle(t *testing.T) {
	c := config.Config{Jellyfin: true, Web: true, Subsonic: true, Username: "media", Password: "test-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin", MetricsToken: strings.Repeat("b", 32)}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}, Music: &library.Music{}})
	m := newMonitor(c, store)
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		path, token string
		status      int
	}{
		{"/Items", creds.Token, 200}, {"/Items", "", 401}, {"/metrics", c.MetricsToken, 200}, {"/metrics", "", 401}, {"/rest/ping.view?f=json", "", 200}, {"/browse/", "", 401},
	} {
		w := request("GET", tc.path, "", tc.token)
		if w.Code != tc.status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s: %d %v", tc.path, w.Code, w.Header())
		}
	}
	// Login decoding must consume the entire bounded body, not just its first value.
	for _, body := range []string{`{"Username":"media","Pw":"test-password"} {}`, `{"Username":"media","Pw":"test-password"}` + strings.Repeat(" ", 9000)} {
		if w := request("POST", "/Users/AuthenticateByName", body, ""); w.Code != 400 {
			t.Fatal("invalid body accepted", w.Code)
		}
	}
	// Subsonic failures, web failures and JSON login share one bounded budget.
	// One Subsonic failure above and two invalid JSON logins consumed 3 tokens.
	for i := 0; i < 17; i++ {
		if w := request("GET", "/rest/ping.view?u=media&p=bad&f=json", "", ""); w.Code != 200 {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/browse/", nil)
	r.SetBasicAuth("media", "wrong")
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("shared throttle missing", w.Code)
	}
	if w := request("POST", "/Users/AuthenticateByName", `{"Username":"media","Pw":"bad"}`, ""); w.Code != 429 {
		t.Fatal("login not throttled", w.Code)
	}
	// Existing authenticated media clients are unaffected by a full login bucket.
	if w := request("GET", "/Items", "", creds.Token); w.Code != 200 {
		t.Fatal("valid bearer throttled", w.Code)
	}
}

func TestAuditGrantIsolation(t *testing.T) {
	c := auth.New("media", "test-password", strings.Repeat("x", 32), "server")
	now := time.Now()
	g := c.StreamGrantFor("web-audio", "a", "a", now.Add(time.Hour))
	if !c.ValidStreamGrantFor("web-audio", g, "a", "a", now) {
		t.Fatal("valid grant rejected")
	}
	for _, scope := range []string{"web", "web-audio-art", "jellyfin", "emby"} {
		if c.ValidStreamGrantFor(scope, g, "a", "a", now) {
			t.Fatal("cross-scope grant", scope)
		}
	}
	if c.ValidStreamGrantFor("web-audio", g, "b", "b", now) || c.ValidStreamGrantFor("web-audio", g, "a", "a", now.Add(2*time.Hour)) || c.ValidStreamGrantFor("web-audio", strings.Repeat(".", 5000), "a", "a", now) || c.ValidToken(g) {
		t.Fatal("invalid grant accepted")
	}
	rotated := auth.New("media", "test-password", strings.Repeat("y", 32), "server")
	if rotated.ValidStreamGrantFor("web-audio", g, "a", "a", now) {
		t.Fatal("rotation did not revoke grant")
	}
}
