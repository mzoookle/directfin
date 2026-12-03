package web

import (
	"directfin/internal/auth"
	"directfin/internal/library"
	"fmt"
	"html"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestUnifiedSearch(t *testing.T) {
	dir := t.TempDir()
	mp4 := filepath.Join(dir, "match.mp4")
	mp3 := filepath.Join(dir, "match.mp3")
	for _, p := range []string{mp4, mp3} {
		if err := os.WriteFile(p, []byte("0123456789"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	movie := &library.Item{ID: "movie", Name: "Match movie", Type: "Movie", Files: []string{mp4}}
	show := &library.Item{ID: "show", Name: "Match show", Type: "Series"}
	ep := &library.Item{ID: "ep", Name: "Pilot", Series: "Match show", Type: "Episode", Files: []string{mp4}}
	tr := &library.Track{ID: "track", Title: "Match track", Artist: "Match artist", Album: "Match album", AlbumID: "album", Path: mp3}
	ar := &library.Artist{ID: "artist", Name: "Match artist"}
	al := &library.Album{ID: "album", Name: "Match album", Artist: "Match artist"}
	m := &library.Music{Tracks: map[string]*library.Track{tr.ID: tr}, Artists: map[string]*library.Artist{ar.ID: ar}, Albums: map[string]*library.Album{al.ID: al}}
	x := &library.Index{Items: map[string]*library.Item{movie.ID: movie, show.ID: show, ep.ID: ep}, Music: m}
	store := &library.Store{}
	store.Store(x)
	a := &Adapter{Store: store, Music: true, Cast: true, CastBase: "http://192.168.1.20:8096", Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin")}
	call := func(path string, login bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if login {
			r.SetBasicAuth("media", "pass")
		}
		r.Header.Set("Range", "bytes=2-4")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if w := call("/browse/?q=match", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := call("/browse/?q=MaTcH", true)
	body := w.Body.String()
	for _, want := range []string{"6 results", "Match movie", "Match show", "Pilot", "Match track", "Match artist", "Match album", `data-player="audio-player"`, `data-player="video-player"`, `href="/browse/cast?track=track"`, `id="audio-player"`, `id="video-player"`} {
		if w.Code != 200 || !strings.Contains(body, want) {
			t.Fatal(w.Code, want, body)
		}
	}
	if strings.Contains(w.Header().Get("Content-Security-Policy"), "upgrade-insecure-requests") {
		t.Fatal("CSP leaked")
	}
	for _, prefix := range []string{"audio", "media"} {
		link := regexp.MustCompile(`href="(/browse/` + prefix + `/[^\"]+)"`).FindStringSubmatch(body)
		if len(link) != 2 {
			t.Fatal(prefix)
		}
		if w := call(html.UnescapeString(link[1]), false); w.Code != 206 || w.Body.String() != "234" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, tc := range []struct{ scope, yes, no string }{{"music", "Match track", "Match movie"}, {"video", "Match movie", "Match track"}} {
		w := call("/browse/?q=match&scope="+tc.scope, true)
		if !strings.Contains(w.Body.String(), tc.yes) || strings.Contains(w.Body.String(), tc.no) {
			t.Fatal(w.Body.String())
		}
	}
	if w := call("/browse/music?q=match", true); !strings.Contains(w.Body.String(), "Match track") || strings.Contains(w.Body.String(), "Match movie") {
		t.Fatal("dedicated search regression")
	}
	a.Music = false
	if w := call("/browse/?q=match", true); strings.Contains(w.Body.String(), "Match track") {
		t.Fatal("disabled music exposed")
	}
	a.Music = true
	store.Store(&library.Index{Items: x.Items})
	if w := call("/browse/?q=match", true); w.Code != 200 || !strings.Contains(w.Body.String(), "Music is still indexing") || !strings.Contains(w.Body.String(), "Match movie") {
		t.Fatal(w.Code, w.Body.String())
	}
	store.Store(&library.Index{Music: m})
	if w := call("/browse/?q=match", true); w.Code != 200 || !strings.Contains(w.Body.String(), "Match track") {
		t.Fatal(w.Code, w.Body.String())
	}
	for i := 0; i < 65; i++ {
		id := fmt.Sprintf("id%02d", i)
		m.Tracks[id] = &library.Track{ID: id, Title: fmt.Sprintf("Page %02d", i), Artist: "", Path: mp3}
	}
	// Publish a complete snapshot before issuing any subsequent requests.
	store.Store(x)
	w = call("/browse/?q=Page&scope=music", true)
	body = w.Body.String()
	if strings.Count(body, `data-player="audio-player"`) != 60 || !strings.Contains(body, "65 results") || !strings.Contains(body, "Next") || strings.Contains(body, "Page 60") {
		t.Fatal("first page")
	}
	w = call("/browse/?q=Page&scope=music&offset=60", true)
	body = w.Body.String()
	if strings.Count(body, `data-player="audio-player"`) != 5 || !strings.Contains(body, "Page 64") || strings.Contains(body, "Page 59") || !strings.Contains(body, "Previous") {
		t.Fatal("second page")
	}
}
