package subsonic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCatalogPreferredAndPlaybackMetadata(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/videos/abcdefghijk" {
			t.Errorf("unexpected fallback: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"videoId":"abcdefghijk","title":"Video title","author":"Uploader","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/videoplayback?sig=abc","bitrate":"128000"}]}`)
	}))
	defer upstream.Close()
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" || r.URL.Query().Get("q") != "Test & artist" || r.URL.Query().Get("limit") != "30" {
			t.Error("wrong catalog request")
		}
		fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Clean title","artist":"Artist","album":"Record","durationSeconds":120},{"videoId":"abcdefghij2","title":"Local song","artist":"Artist","durationSeconds":120},{"videoId":"invalid","title":"Bad","artist":"Artist","durationSeconds":120}]}`)
	}))
	defer catalog.Close()
	p := NewRemoteMusic(upstream.URL, "combined", catalog.URL)
	res := p.search(context.Background(), "Test & artist", map[string]bool{remoteKey("Local song", "Artist"): true})
	if len(res) != 1 || res[0]["album"] != "Record" || res[0]["id"] != "yt:abcdefghijk" {
		t.Fatalf("wrong catalog results: %#v", res)
	}
	song, err := p.getSong(context.Background(), "abcdefghijk")
	if err != nil || song["title"] != "Clean title" || song["album"] != "Record" {
		t.Fatalf("metadata: %#v %v", song, err)
	}
}
func TestCatalogFallback(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghijk","title":"Fallback","author":"Artist","lengthSeconds":120}]`)
	}))
	defer upstream.Close()
	for _, mode := range []string{"empty", "bad", "redirect", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "empty":
					fmt.Fprint(w, `{"songs":[]}`)
				case "bad":
					fmt.Fprint(w, `<html>`)
				case "redirect":
					http.Redirect(w, r, "/private", 302)
				default:
					http.Error(w, "unavailable", 503)
				}
			}))
			defer catalog.Close()
			p := NewRemoteMusic(upstream.URL, "combined", catalog.URL)
			got := p.search(context.Background(), "Example", nil)
			if len(got) != 1 || got[0]["title"] != "Fallback" {
				t.Fatalf("wrong fallback: %#v", got)
			}
		})
	}
}
func TestCatalogCacheBound(t *testing.T) {
	c := newMusicCatalog("https://catalog.example")
	for i := 0; i < catalogCacheLimit+3; i++ {
		c.remember(catalogSong{ID: fmt.Sprintf("%011d", i), Title: "Track", Artist: "Artist", Duration: 120})
	}
	if len(c.cache) != catalogCacheLimit {
		t.Fatal(len(c.cache))
	}
	c.cache["expired"] = catalogEntry{song: catalogSong{ID: "expired"}, expires: time.Now().Add(-time.Second)}
	if _, ok := c.lookup("expired"); ok {
		t.Fatal("expired entry returned")
	}
}
