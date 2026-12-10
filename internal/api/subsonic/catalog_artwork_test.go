package subsonic

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type artworkTransport func(*http.Request) (*http.Response, error)

func (f artworkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCatalogArtworkURL(t *testing.T) {
	for _, s := range []string{"http://lh3.googleusercontent.com/x", "https://lh3.googleusercontent.com.evil.test/x", "https://lh3.googleusercontent.com@evil.test/x", "https://lh3.googleusercontent.com:444/x", "https://127.0.0.1/x", "https://lh3.googleusercontent.com/x#x", "https://lh3.googleusercontent.com/\\x"} {
		if catalogArtworkURL(s) != nil {
			t.Errorf("accepted %q", s)
		}
	}
	if catalogArtworkURL("https://lh3.googleusercontent.com/a=w544-h544") == nil {
		t.Fatal("valid artwork rejected")
	}
}
func TestCatalogArtworkProxyAndCache(t *testing.T) {
	p := NewRemoteMusic("https://invidious.example", "combined", "http://catalog.example")
	a := CatalogArtist{ID: browseArtistID, Name: "Artist", Artwork: "https://yt3.ggpht.com/a"}
	al := CatalogAlbum{ID: browseAlbumID, Title: "Album", Artist: "Artist", Artwork: "https://lh3.googleusercontent.com/b"}
	p.rememberDiscoveryArt([]CatalogArtist{a}, []CatalogAlbum{al})
	if a.Subsonic()["coverArt"] != a.Key() || al.Subsonic()["coverArt"] != al.Key() {
		t.Fatal("missing cover art IDs")
	}
	p.catalog.remember(catalogSong{ID: "abcdefghijk", Title: "Song", Artist: "Artist", Duration: 120, Artwork: al.Artwork})
	calls := 0
	p.metadata.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Range") != "" {
			t.Fatal("forwarded client headers")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader("\xff\xd8\xff\xe0art")), Request: r}, nil
	})
	for _, id := range []string{a.Key(), al.Key(), "yt:abcdefghijk", al.Key()} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", "private")
		r.Header.Set("Cookie", "private")
		w := httptest.NewRecorder()
		var err error
		if IsRemoteTrack(id) {
			err = p.CoverTrack(w, r, id)
		} else {
			err = p.CoverEntity(w, r, id)
		}
		if err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Body.Len() == 0 {
			t.Fatalf("artwork %s: %v %d", id, err, w.Code)
		}
	}
	if calls != 2 {
		t.Fatalf("cache missed: %d", calls)
	}
	w := httptest.NewRecorder()
	if err := p.CoverEntity(w, httptest.NewRequest("HEAD", "/", nil), a.Key()); err != nil || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "" {
		t.Fatal("HEAD")
	}
	if err := p.CoverEntity(w, httptest.NewRequest("GET", "/", nil), "https://evil.test/x"); err == nil {
		t.Fatal("invalid ID")
	}
}
func TestCatalogArtworkFallbackAndReject(t *testing.T) {
	p := NewRemoteMusic("https://invidious.example", "combined", "http://catalog.example")
	p.catalog.remember(catalogSong{ID: "abcdefghijk", Title: "Song", Artist: "Artist", Duration: 120, Artwork: "https://lh3.googleusercontent.com/b"})
	p.metadata.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() == "lh3.googleusercontent.com" {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://evil.test/x"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		if r.URL.Hostname() != "invidious.example" {
			t.Fatal("followed redirect")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader("\xff\xd8\xff\xe0art")), Request: r}, nil
	})
	w := httptest.NewRecorder()
	if err := p.CoverTrack(w, httptest.NewRequest("GET", "/", nil), "yt:abcdefghijk"); err != nil || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("fallback %v", err)
	}
	p.metadata.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader("<html>no</html>")), Request: r}, nil
	})
	a := CatalogArtist{ID: browseArtistID, Name: "Artist", Artwork: "https://yt3.ggpht.com/a"}
	p.rememberDiscoveryArt([]CatalogArtist{a}, nil)
	w = httptest.NewRecorder()
	if err := p.CoverEntity(w, httptest.NewRequest("GET", "/", nil), a.Key()); err == nil || w.Body.Len() != 0 {
		t.Fatal("HTML accepted")
	}
}
func TestCatalogImageBounds(t *testing.T) {
	c := newMusicCatalog("https://catalog.example")
	for i := 0; i < 100; i++ {
		c.rememberImage(string(rune(i+1)), catalogImage{make([]byte, remoteArtLimit), "image/png", time.Now().Add(time.Minute)})
	}
	if c.imageBytes > catalogImageBudget || len(c.images) > catalogImageLimit {
		t.Fatal("cache bound")
	}
	p := NewRemoteMusic("https://invidious.example", "combined", "http://catalog.example")
	var count int
	p.metadata.Transport = artworkTransport(func(r *http.Request) (*http.Response, error) {
		count++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"artist":{"id":"UCabcdefghijklmnopqrstuv","name":"Artist","artworkUrl":"https://yt3.ggpht.com/a"},"albums":[]}`)), Request: r}, nil
	})
	if _, _, err := p.BrowseArtist(context.Background(), artistPrefix+browseArtistID); err != nil {
		t.Fatal(err)
	}
	if raw, ok := p.catalog.artRef(artistPrefix + browseArtistID); !ok || raw == "" || count != 1 {
		t.Fatal("missing artwork reference")
	}
}
