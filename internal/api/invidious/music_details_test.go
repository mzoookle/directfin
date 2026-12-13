package invidious

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type artworkTransport func(*http.Request) (*http.Response, error)

func (f artworkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCatalogDetailsAndArtwork(t *testing.T) {
	const artist = "UCabcdefghijklmnopqrstuv"
	const playlist = "OLAK5uy_release123"
	const art = "https://lh3.googleusercontent.com/cover=w544-h544"
	const release = `{"id":"MPREb_one","title":"Album","artist":"Artist","artistId":"` + artist + `","playlistId":"` + playlist + `","trackCount":2,"artworkUrl":"` + art + `"}`
	var status atomic.Int32
	status.Store(404)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/search" {
			io.WriteString(w, `[]`)
			return
		}
		if r.URL.Query().Has("html") {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(500)
			io.WriteString(w, "<html>login</html>")
			return
		}
		if r.URL.Query().Has("fields") && r.URL.Query().Get("fields") == "retry" {
			w.Header().Set("Retry-After", "5")
		}
		w.WriteHeader(int(status.Load()))
		if status.Load() == 200 {
			if strings.HasSuffix(r.URL.Path, "/releases") {
				io.WriteString(w, `{"playlists":[],"continuation":"next"}`)
			} else if strings.Contains(r.URL.Path, "playlists") {
				io.WriteString(w, `{"playlistId":"`+playlist+`","title":"Canonical","isListed":true,"videos":[{"videoId":"abcdefghijk","title":"Canonical song"},{"videoId":"ABCDEFGHIJK","title":"Other"}]}`)
			} else {
				io.WriteString(w, `{"authorId":"`+artist+`","author":"Canonical artist","tabs":["videos"]}`)
			}
		} else {
			io.WriteString(w, `{"error":"missing"}`)
		}
	}))
	defer upstream.Close()
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credential leak")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/albums":
			io.WriteString(w, `{"albums":[`+release+`]}`)
		case "/v1/album":
			io.WriteString(w, `{"album":`+release+`,"songs":[{"videoId":"abcdefghijk","title":"First","artist":"Artist","durationSeconds":123},{"videoId":"abcdefghijk","title":"Repeat","artist":"Artist","durationSeconds":123},{"videoId":"invalid","title":"bad","artist":"Artist","durationSeconds":123}]}`)
		case "/v1/artist":
			io.WriteString(w, `{"artist":{"id":"`+artist+`","name":"Artist","artworkUrl":"`+art+`"},"albums":[`+release+`]}`)
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer sidecar.Close()
	a, e := New(Config{Upstream: upstream.URL, Key: strings.Repeat("k", 32), CatalogURL: sidecar.URL})
	if e != nil {
		t.Fatal(e)
	}
	call := func(path, key, marker string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set(KeyHeader, key)
		r.Header.Set(CatalogHeader, marker)
		r.Header.Set("Cookie", "secret")
		r.Header.Set("Authorization", "secret")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	key := strings.Repeat("k", 32)
	albumPath := "/api/v1/playlists/" + playlist
	artistPath := "/api/v1/channels/" + artist
	call(albumPath, key, "music", 404)
	call(artistPath, "wrong", "music", 401)
	call(artistPath, key, "", 404)
	if calls.Load() != 0 {
		t.Fatal("unexpected catalog calls")
	}
	w := call("/api/v1/search?q=album&type=playlist", key, "music", 200)
	var hits []map[string]any
	if json.Unmarshal(w.Body.Bytes(), &hits) != nil || len(hits) != 1 {
		t.Fatal(w.Body.String())
	}
	image, _ := hits[0]["playlistThumbnail"].(string)
	if !catalogArtPath.MatchString(image) || strings.Contains(w.Body.String(), "googleusercontent") {
		t.Fatal(w.Body.String())
	}
	w = call(albumPath, key, "music", 200)
	var page map[string]any
	if json.Unmarshal(w.Body.Bytes(), &page) != nil || page["videoCount"] != float64(2) || page["playlistId"] != playlist {
		t.Fatal(w.Body.String())
	}
	rows := page["videos"].([]any)
	if rows[1].(map[string]any)["index"] != float64(1) {
		t.Fatal(rows)
	}
	call(albumPath+"?page=2", key, "music", 404)
	call(albumPath, key, "", 404)
	w = call(artistPath+"?fields=author,tabs", key, "music", 200)
	if !strings.Contains(w.Body.String(), `"tabs":["releases"]`) {
		t.Fatal(w.Body.String())
	}
	w = call(artistPath+"/releases", key, "music", 200)
	if !strings.Contains(w.Body.String(), playlist) {
		t.Fatal(w.Body.String())
	}
	call(artistPath+"/releases?continuation=next", key, "music", 404)
	before := calls.Load()
	for _, n := range []int32{401, 403, 429, 302} {
		status.Store(n)
		want := 502
		if n == 429 {
			want = 429
		}
		call(artistPath, key, "music", want)
	}
	status.Store(500)
	call(artistPath+"?fields=retry", key, "music", 502)
	call(artistPath+"?html=1", key, "music", 502)
	if calls.Load() != before {
		t.Fatal("refusal bypassed")
	}
	status.Store(200)
	w = call(albumPath, key, "music", 200)
	if !strings.Contains(w.Body.String(), `"title":"Canonical"`) || !strings.Contains(w.Body.String(), `"title":"Other"`) || !strings.Contains(w.Body.String(), image) {
		t.Fatal(w.Body.String())
	}
	w = call(artistPath, key, "music", 200)
	if !strings.Contains(w.Body.String(), `"tabs":["videos","releases"]`) || !strings.Contains(w.Body.String(), "Canonical artist") {
		t.Fatal(w.Body.String())
	}
	w = call(artistPath+"/releases", key, "music", 200)
	if !strings.Contains(w.Body.String(), `"continuation":"next"`) {
		t.Fatal(w.Body.String())
	}
	// No network needed: intercept only the exact registered HTTPS image request.
	var artCalls atomic.Int32
	a.catalog.client.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		artCalls.Add(1)
		if r.URL.String() != art || r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected image request")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n"))}, nil
	})
	call(image, "wrong", "", 401)
	call(image+"?url=https://evil.test", key, "", 400)
	call("/ggpht/dfcatalog_"+strings.Repeat("a", 64), key, "", 404)
	call(image, key, "", 200)
	if artCalls.Load() != 1 {
		t.Fatal(artCalls.Load())
	}
	a.catalog.details.mu.Lock()
	v := a.catalog.details.art[image]
	v.Expires = time.Now().Add(-time.Second)
	a.catalog.details.art[image] = v
	a.catalog.details.mu.Unlock()
	call(image, key, "", 404)
}
func TestCatalogArtworkAllowlist(t *testing.T) {
	for _, s := range []string{"http://lh3.googleusercontent.com/a", "https://lh3.googleusercontent.com.evil.test/a", "https://evil.test/a", "https://user@lh3.googleusercontent.com/a", "https://lh3.googleusercontent.com:8080/a", "https://lh3.googleusercontent.com/a#x"} {
		if approvedCatalogArtwork(s) {
			t.Fatal(s)
		}
	}
	if !approvedCatalogArtwork("https://lh3.googleusercontent.com/a=w544-h544") {
		t.Fatal("valid art rejected")
	}
}
