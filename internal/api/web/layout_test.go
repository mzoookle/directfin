package web

import (
	"directfin/internal/auth"
	"directfin/internal/library"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLibraryLayoutCapabilities(t *testing.T) {
	movies := &library.Item{ID: "movies", Name: "Movies", Type: "CollectionFolder"}
	tv := &library.Item{ID: "tv", Name: "TV Shows", Type: "CollectionFolder"}
	s := &library.Store{}
	s.Store(&library.Index{Views: []*library.Item{movies, tv}, Items: map[string]*library.Item{"movies": movies, "tv": tv, "m": {ID: "m", Name: "Example Movie", Type: "Movie", Parent: "movies", Files: []string{"/media/example.mp4"}}, "s": {ID: "s", Type: "Series", Parent: "tv"}}, Music: &library.Music{Tracks: map[string]*library.Track{"t": {ID: "t"}}, Artists: map[string]*library.Artist{"a": {ID: "a"}}, Albums: map[string]*library.Album{"al": {ID: "al"}}}})
	a := &Adapter{Store: s, Credentials: auth.New("media", "long-password", strings.Repeat("x", 32), "directfin"), Music: true, Cast: true, CastBase: "https://media.example.test"}
	call := func(path string) string {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.SetBasicAuth("media", "long-password")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	root := call("/browse/")
	for _, want := range []string{`class="name" href="/browse/?parent=movies"`, `class="name" href="/browse/?parent=tv"`, `class="name" href="/browse/music"`, `1 movie`, `1 show`, `1 track`, `title="Watch history is not supported"`, `title="Watchlists are not supported"`, `title="Playlists are not supported"`, `title="Saved playback queues are not supported"`, `Select a file to cast`} {
		if !strings.Contains(root, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, title := range []string{"Watch history is not supported", "Watchlists are not supported", "Playlists are not supported", "Saved playback queues are not supported"} {
		if !strings.Contains(root, `<button disabled title="`+title+`">`) {
			t.Errorf("not disabled: %s", title)
		}
	}
	music := call("/browse/music")
	for _, want := range []string{"1 artist", "1 album", "1 track"} {
		if !strings.Contains(music, want) {
			t.Errorf("missing %s", want)
		}
	}
	a.Music = false
	a.Cast = false
	root = call("/browse/")
	if strings.Contains(root, `href="/browse/music"`) || !strings.Contains(root, `class="library-tile tile-music" aria-disabled="true"`) || !strings.Contains(root, "Disabled on this server") {
		t.Fatal("disabled capability presented as available")
	}
	movie := call("/browse/?parent=movies")
	if !strings.Contains(movie, `<button disabled class="cast-action"`) || strings.Contains(movie, `href="/browse/cast?`) || !strings.Contains(movie, `data-player="video-player"`) {
		t.Fatal("disabled Cast or playback regression")
	}
}
