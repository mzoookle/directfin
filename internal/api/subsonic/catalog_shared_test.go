package subsonic

import (
	"context"
	"directfin/internal/api/invidious"
	"directfin/internal/musiccatalog"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Integration contract: Web uses the same RemoteMusic as Subsonic. Both that
// provider and the authenticated Invidious adapter share the same public bytes.
func TestSharedCatalogAcrossProtocols(t *testing.T) {
	const artist = "UCabcdefghijklmnopqrstuv"
	const raw = "https://lh3.googleusercontent.com/shared"
	const key = "kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk"
	var calls atomic.Int32
	side := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/artist" || r.URL.Query().Get("id") != artist || r.Header.Get(invidious.KeyHeader) != "" {
			t.Error("unexpected catalog request")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"artist":{"id":"`+artist+`","name":"Artist","artworkUrl":"`+raw+`"},"albums":[]}`)
	}))
	defer side.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"authorId":"`+artist+`","author":"Artist","tabs":["videos"]}`)
	}))
	defer up.Close()
	shared := musiccatalog.NewProvider()
	remote := NewRemoteMusic(up.URL, "combined", side.URL).WithCatalogProvider(shared)
	if remote == nil {
		t.Fatal("missing remote provider")
	}
	if _, _, err := remote.BrowseArtist(context.Background(), artistPrefix+artist); err != nil {
		t.Fatal(err)
	}
	remote.metadata.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != raw {
			t.Errorf("unexpected image origin: %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n"))}, nil
	})
	w := httptest.NewRecorder()
	if err := remote.CoverEntity(w, httptest.NewRequest("GET", "/", nil), artistPrefix+artist); err != nil {
		t.Fatal(err)
	}
	a, err := invidious.New(invidious.Config{Upstream: up.URL, Key: key, CatalogURL: side.URL, CatalogProvider: shared})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set(invidious.KeyHeader, token)
		r.Header.Set(invidious.CatalogHeader, "music")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	profile := call("/api/v1/channels/"+artist, key, 200)
	var row struct {
		Thumbnails []struct {
			URL string `json:"url"`
		} `json:"authorThumbnails"`
	}
	if json.Unmarshal(profile.Body.Bytes(), &row) != nil || len(row.Thumbnails) != 1 || calls.Load() != 1 {
		t.Fatal("artist cache not shared")
	}
	path := row.Thumbnails[0].URL
	call(path, "invalid", 401)
	image := call(path, key, 200)
	if image.Header().Get("Content-Type") != "image/png" || image.Body.String() != w.Body.String() {
		t.Fatal("artwork cache not shared")
	}
}
