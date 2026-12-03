package web

import (
	"directfin/internal/auth"
	"directfin/internal/library"
	"html"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMusicWeb(t *testing.T) {
	p := filepath.Join(t.TempDir(), "song.flac")
	if e := os.WriteFile(p, []byte("0123456789"), 0600); e != nil {
		t.Fatal(e)
	}
	tr := &library.Track{ID: "track", Title: "A <song>", Artist: "Artist", Path: p, AlbumID: "album", Number: 1}
	al := &library.Album{ID: "album", Name: "Album", Artist: "Artist", ArtistID: "artist", Tracks: []*library.Track{tr}}
	ar := &library.Artist{ID: "artist", Name: "Artist", Albums: []*library.Album{al}}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{"track": tr}, Albums: map[string]*library.Album{"album": al}, Artists: map[string]*library.Artist{"artist": ar}}})
	a := &Adapter{Store: store, Music: true, Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin")}
	call := func(path string, login, rng bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if login {
			r.SetBasicAuth("media", "pass")
		}
		if rng {
			r.Header.Set("Range", "bytes=2-4")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if w := call("/browse/music", false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("/browse/music?kind=artists", true, false); w.Code != 200 || !strings.Contains(w.Body.String(), "Artist") {
		t.Fatal(w.Code, w.Body.String())
	}
	w := call("/browse/music?kind=album&id=album", true, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<audio") || strings.Contains(w.Body.String(), "A <song>") {
		t.Fatal(w.Code, w.Body.String())
	}
	link := regexp.MustCompile(`href="(/browse/audio/[^\"]+)"`).FindStringSubmatch(w.Body.String())
	if len(link) != 2 {
		t.Fatal(w.Body.String())
	}
	if w := call(html.UnescapeString(link[1]), false, true); w.Code != 206 || w.Body.String() != "234" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call("/browse/audio/track", false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	a.Music = false
	if w := call("/browse/music", true, false); w.Code != 404 {
		t.Fatal(w.Code)
	}
}

func TestMusicCast(t *testing.T) {
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.mp3")
	cover := filepath.Join(dir, "cover.png")
	for _, p := range []string{audio, cover} {
		if err := os.WriteFile(p, []byte("0123456789"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tr := &library.Track{ID: "track", Title: "Song <one>", Artist: "Artist", Album: "Album", AlbumArtist: "Album Artist", AlbumID: "album", Path: audio, Disc: 2, Number: 3}
	al := &library.Album{ID: "album", Name: "Album", Artist: "Album Artist", Cover: cover, Tracks: []*library.Track{tr}}
	s := &library.Store{}
	movies := &library.Item{ID: "movies", Name: "Movies"}
	tv := &library.Item{ID: "tv", Name: "TV Shows"}
	s.Store(&library.Index{Items: map[string]*library.Item{"movies": movies, "tv": tv}, Views: []*library.Item{movies, tv}, Music: &library.Music{Tracks: map[string]*library.Track{"track": tr}, Albums: map[string]*library.Album{"album": al}}})
	a := &Adapter{Store: s, Music: true, Cast: true, CastBase: "http://192.168.1.20:8096", Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin")}
	call := func(method, path string, login bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if login {
			r.SetBasicAuth("media", "pass")
		}
		r.Header.Set("Range", "bytes=2-4")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	root := call("GET", "/browse/", true)
	if root.Code != 200 || !strings.Contains(root.Body.String(), `class="name" href="/browse/music">Music`) || strings.Count(root.Body.String(), `class="library-tile tile-`) != 3 {
		t.Fatal(root.Code, root.Body.String())
	}
	if strings.Contains(root.Header().Get("Content-Security-Policy"), "upgrade-insecure-requests") {
		t.Fatal("root CSP changed")
	}
	w := call("GET", "/browse/music?kind=tracks", true)
	if !strings.Contains(w.Body.String(), `href="/browse/cast?track=track"`) || !strings.Contains(w.Body.String(), `data-url="http://192.168.1.20:8096/browse/audio/track?grant=`) {
		t.Fatal(w.Body.String())
	}
	if call("GET", "/browse/cast?track=track", false).Code != 401 {
		t.Fatal("anonymous controller")
	}
	cw := call("GET", "/browse/cast?track=track", true)
	if cw.Code != 200 || !strings.Contains(cw.Body.String(), `data-type="audio/mpeg"`) || !strings.Contains(cw.Body.String(), `data-artist="Artist"`) || !strings.Contains(cw.Body.String(), `data-album="Album"`) || !strings.Contains(cw.Body.String(), `data-album-artist="Album Artist"`) || !strings.Contains(cw.Body.String(), `data-disc="2" data-number="3"`) || strings.Contains(cw.Body.String(), "Song <one>") {
		t.Fatal(cw.Code, cw.Body.String())
	}
	getURL := func(attr string) string {
		m := regexp.MustCompile(attr + `="([^\"]+)"`).FindStringSubmatch(cw.Body.String())
		if len(m) != 2 {
			t.Fatal("missing " + attr)
		}
		return strings.TrimPrefix(html.UnescapeString(m[1]), a.CastBase)
	}
	audioURL, artURL := getURL("data-url"), getURL("data-art")
	for _, p := range []string{audioURL, artURL} {
		w := call("GET", p, false)
		if w.Code != 206 || w.Body.String() != "234" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatal(w.Code, w.Body.String())
		}
		if call("OPTIONS", p, false).Code != 204 {
			t.Fatal("preflight")
		}
		if call("GET", strings.Split(p, "?")[0], false).Code != 401 {
			t.Fatal("missing grant")
		}
	}
	wrong := strings.Split(artURL, "?")[0] + "?" + strings.Split(audioURL, "?")[1]
	if call("GET", wrong, false).Code != 401 {
		t.Fatal("cross scope grant")
	}
	if call("GET", strings.Replace(audioURL, "/track?", "/other?", 1), false).Code != 401 {
		t.Fatal("cross track grant")
	}
	if call("GET", "/browse/cast?track=absent", true).Code != 404 {
		t.Fatal("unknown track")
	}
	a.Cast = false
	if call("GET", "/browse/cast?track=track", true).Code != 404 || call("GET", artURL, false).Code != 404 {
		t.Fatal("disabled cast")
	}
	if strings.Contains(call("GET", "/browse/music?kind=tracks", true).Body.String(), "/browse/cast?") {
		t.Fatal("disabled cast link")
	}
	a.Music = false
	if strings.Contains(call("GET", "/browse/", true).Body.String(), `href="/browse/music"`) {
		t.Fatal("disabled music link")
	}
	a.Music = true
	s.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{"track": tr}}})
	if w := call("GET", "/browse/", true); w.Code != 200 || !strings.Contains(w.Body.String(), `class="name" href="/browse/music">Music`) {
		t.Fatal("music-only landing", w.Code)
	}
	a.Cast = true
	if call("GET", "/browse/cast?track=track", true).Code != 200 {
		t.Fatal("music-only cast")
	}
}
