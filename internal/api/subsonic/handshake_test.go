package subsonic

import (
	"directfin/internal/auth"
	"directfin/internal/library"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicExtensionDiscovery(t *testing.T) {
	a := &Adapter{
		Store:       &library.Store{},
		Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin"),
	}
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/rest/getOpenSubsonicExtensions?f=json", "ok"},
		{"/rest/getOpenSubsonicExtensions.view?f=json", "ok"},
		{"/rest/ping.view?f=json", "failed"},
		{"/rest/getArtists.view?f=json", "failed"},
		{"/rest/ping.view?u=media&p=wrong&f=json", "failed"},
		{"/rest/ping.view?u=media&p=pass&f=json", "ok"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			a.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
			var result struct {
				Response struct {
					Status     string `json:"status"`
					Extensions []struct {
						Name     string `json:"name"`
						Versions []int  `json:"versions"`
					} `json:"openSubsonicExtensions"`
				} `json:"subsonic-response"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Response.Status != tc.want {
				t.Fatalf("status = %q, want %q", result.Response.Status, tc.want)
			}
			if strings.Contains(tc.path, "getOpenSubsonicExtensions") {
				found := false
				for _, ext := range result.Response.Extensions {
					if ext.Name == "songLyrics" && len(ext.Versions) == 1 && ext.Versions[0] == 1 {
						found = true
					}
				}
				if !found {
					t.Fatal("songLyrics extension missing")
				}
			}
		})
	}
}
