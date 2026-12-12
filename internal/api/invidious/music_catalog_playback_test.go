package invidious

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCatalogSongUsesExistingPlaybackGrants(t *testing.T) {
	const id = "12345678901"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(CatalogHeader) != "" {
			t.Error("client header leaked")
		}
		switch r.URL.Path {
		case "/api/v1/search":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		case "/api/v1/videos/" + id:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"videoId":"12345678901","formatStreams":[{"url":"/videoplayback?example=1"}]}`))
		case "/videoplayback":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("media"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" {
			t.Error("catalog called during playback")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"songs":[{"videoId":"12345678901","title":"Catalog song","artist":"Artist","durationSeconds":100}]}`))
	}))
	defer sidecar.Close()
	f := &fakeAuthorizer{key: "per-user-key", revision: 1}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), CatalogURL: sidecar.URL}, f)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		r.Header.Set(CatalogHeader, "music")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, want, w.Body.String())
		}
		return w
	}
	var hits []struct {
		VideoID string `json:"videoId"`
	}
	if err := json.Unmarshal(get("/api/v1/search?q=song&type=video", f.key, 200).Body.Bytes(), &hits); err != nil || len(hits) != 1 || hits[0].VideoID != id {
		t.Fatal(hits, err)
	}
	var v struct{ FormatStreams []struct{ URL string } }
	if err := json.Unmarshal(get("/api/v1/videos/"+hits[0].VideoID, f.key, 200).Body.Bytes(), &v); err != nil || len(v.FormatStreams) != 1 {
		t.Fatal(v, err)
	}
	u, err := url.Parse(v.FormatStreams[0].URL)
	if err != nil || u.Host != "directfin.example" || u.Query().Get("df") == "" || u.Query().Has("example") {
		t.Fatal("invalid grant URL")
	}
	get(u.RequestURI(), "", 200)
	f.key = "rotated"
	get(u.RequestURI(), "", 401)
}
