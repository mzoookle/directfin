package invidious

import (
	"directfin/internal/musiccatalog"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSharedCatalogCacheAuthorization(t *testing.T) {
	const artist = "UCabcdefghijklmnopqrstuv"
	const raw = "https://lh3.googleusercontent.com/shared"
	const key = "kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk"
	var calls, artCalls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"authorId":"`+artist+`","author":"Artist","tabs":["videos"]}`)
	}))
	defer up.Close()
	side := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"artist":{"id":"`+artist+`","name":"Artist","artworkUrl":"`+raw+`"},"albums":[]}`)
	}))
	defer side.Close()
	shared := musiccatalog.NewProvider()
	cfg := Config{Upstream: up.URL, Key: key, CatalogURL: side.URL, CatalogProvider: shared}
	a, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	b, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	call := func(a *Adapter, path, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set(KeyHeader, token)
		r.Header.Set(CatalogHeader, "music")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d want %d: %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	path := "/api/v1/channels/" + artist
	w := call(a, path, key, 200)
	var row struct {
		Thumbnails []struct {
			URL string `json:"url"`
		} `json:"authorThumbnails"`
	}
	if json.Unmarshal(w.Body.Bytes(), &row) != nil || len(row.Thumbnails) != 1 {
		t.Fatal(w.Body.String())
	}
	art := row.Thumbnails[0].URL
	call(b, art, key, 404) // shared bytes do not confer a reference
	call(b, path, "bad", 401)
	call(b, path, key, 200)
	if calls.Load() != 1 {
		t.Fatal("duplicate detail request")
	}
	a.catalog.client.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		artCalls.Add(1)
		if r.URL.String() != raw {
			t.Fatal("unexpected artwork URL")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n"))}, nil
	})
	call(a, art, key, 200)
	call(b, art, "bad", 401)
	call(b, art, key, 200)
	if artCalls.Load() != 1 {
		t.Fatal("image cache miss")
	}
}
