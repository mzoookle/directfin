package server

import (
	"directfin/internal/config"
	"directfin/internal/library"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDedicatedListeners(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, Plex: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin", PlexToken: strings.Repeat("b", 32)}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}})
	m := newMonitor(c, store)
	em := protocolListener(m, "emby")
	px := protocolListener(m, "plex")
	for _, tc := range []struct {
		h                   http.Handler
		method, path, token string
		code                int
		content             string
	}{
		{em, "GET", "/System/Info/Public", "", 200, "Emby Server"},
		{em, "GET", "/emby/System/Info/Public", "", 200, "Emby Server"},
		{m, "GET", "/System/Info/Public", "", 200, "Jellyfin Server"},
		{m, "GET", "/System/Ping", "", 200, "Jellyfin Server"},
		{em, "GET", "/System/Ping", "", 200, "Emby Server"},
		{m, "GET", "/Users/Public", "", 200, "[]"},
		{m, "GET", "/QuickConnect/Enabled", "", 200, "false"},
		{em, "GET", "/Items", "", 401, ""},
		{px, "GET", "/identity", "", 200, "Directfin"},
		{px, "GET", "/library/sections", c.PlexToken, 200, "MediaContainer"},
		{px, "GET", "/library/sections", "", 401, ""},
		{px, "GET", "/readyz", "", 200, "ready"},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("X-Plex-Token", tc.token)
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		tc.h.ServeHTTP(w, r)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.content) {
			t.Fatalf("%s got %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}
