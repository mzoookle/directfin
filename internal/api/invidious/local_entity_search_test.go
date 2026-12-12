package invidious

import (
	"directfin/internal/library"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func entitySearchFixture(n int) *library.Music {
	m := &library.Music{Tracks: map[string]*library.Track{}, Albums: map[string]*library.Album{}, Artists: map[string]*library.Artist{}}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("%02d", i)
		ar := &library.Artist{ID: "artist-" + id, Name: "Artist " + id}
		al := &library.Album{ID: "album-" + id, ArtistID: ar.ID, Name: "Album " + id, Artist: ar.Name, Cover: "/private/cover.jpg"}
		t := &library.Track{ID: "track-" + id, AlbumID: al.ID, ArtistID: ar.ID, Artist: ar.Name, Album: al.Name, Title: "Song", Size: 100, Duration: 60, Path: "/private/song.flac"}
		al.Tracks = []*library.Track{t, t}
		ar.Albums = []*library.Album{al}
		m.Tracks[t.ID] = t
		m.Albums[al.ID] = al
		m.Artists[ar.ID] = ar
	}
	empty := &library.Artist{ID: "empty", Name: "Artist Empty"}
	bad := &library.Album{ID: "empty-album", ArtistID: empty.ID, Name: "Album Empty", Artist: empty.Name}
	t := &library.Track{ID: "bad", AlbumID: bad.ID, Title: "Bad", Path: "/private/bad.exe", Size: 1, Duration: 1}
	bad.Tracks = []*library.Track{t}
	empty.Albums = []*library.Album{bad}
	m.Tracks[t.ID] = t
	m.Albums[bad.ID] = bad
	m.Artists[empty.ID] = empty
	return m
}

func TestLocalEntitySearchModes(t *testing.T) {
	var calls atomic.Int32
	var status atomic.Int32
	status.Store(200)
	aid, pid := LocalArtistID("artist-00"), LocalAlbumID("album-00")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(CatalogHeader) != "" || r.Header.Get(MusicSourceHeader) != "" {
			t.Error("private headers forwarded")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(int(status.Load()))
		if status.Load() != 200 {
			fmt.Fprint(w, `{"error":"unavailable"}`)
			return
		}
		switch r.URL.Query().Get("type") {
		case "channel":
			fmt.Fprintf(w, `[{"type":"channel","authorId":"UCabcdefghijklmnopqrstuv","author":"Artist 00"},{"type":"channel","authorId":%q,"author":"Spoof"}]`, aid)
		case "playlist":
			fmt.Fprintf(w, `[{"type":"playlist","playlistId":"OLAK5uy_remote","title":"Album 00","author":"Artist 00"},{"type":"playlist","playlistId":"PLordinary","title":"Playlist"},{"type":"playlist","playlistId":%q,"title":"Spoof"}]`, "VL"+pid)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, e := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	store.Store(&library.Index{Music: entitySearchFixture(25)})
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	call := func(path, mode, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		r.Header.Set(CatalogHeader, "music")
		if mode != "" {
			r.Header.Set(MusicSourceHeader, mode)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d %s", path, mode, w.Code, want, w.Body.String())
		}
		return w
	}
	rows := func(w *httptest.ResponseRecorder) []map[string]any {
		t.Helper()
		var result []map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		if strings.Contains(w.Body.String(), "/private/") || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("private data or cache policy")
		}
		return result
	}
	for _, tc := range []struct {
		kind, query, id, field string
		remoteCount            int
	}{
		{"channel", "Artist", aid, "authorId", 1}, {"playlist", "Album", pid, "playlistId", 2},
	} {
		path := "/api/v1/search?type=" + tc.kind + "&q=" + tc.query
		calls.Store(0)
		call(path, "local", "", 401)
		got := rows(call(path, "local", auth.key, 200))
		if len(got) != 20 || got[0][tc.field] != tc.id || got[0]["isListed"] != false {
			t.Fatal(got)
		}
		if tc.kind == "playlist" && (got[0]["videoCount"] != float64(1) || got[0]["playlistThumbnail"] != localArtPrefix+pid) {
			t.Fatal(got[0])
		}
		next := rows(call(path+"&page=2", "local", auth.key, 200))
		if len(next) != 5 {
			t.Fatal(next)
		}
		if len(rows(call(path+"&page=3", "local", auth.key, 200))) != 0 {
			t.Fatal("third page")
		}
		call(path+"&sort_by=popular", "local", auth.key, 400)
		if calls.Load() != 0 {
			t.Fatal("local entity search contacted upstream")
		}
		got = rows(call(path, "combined", auth.key, 200))
		if len(got) != 20+tc.remoteCount || got[0][tc.field] != tc.id {
			t.Fatal(got)
		}
		if got[20][tc.field] == tc.id || got[20]["author"] != "Artist 00" {
			t.Fatal("remote same-name entity not retained", got[20:])
		}
		for _, mode := range []string{"remote", ""} {
			got = rows(call(path, mode, auth.key, 200))
			if len(got) != tc.remoteCount || got[0][tc.field] == tc.id {
				t.Fatal(got)
			}
		}
		got = rows(call(path+"&page=2", "combined", auth.key, 200))
		if len(got) != tc.remoteCount || got[0][tc.field] == tc.id {
			t.Fatal("later page changed")
		}
		auth.localStatus = 403
		call(path, "local", auth.key, 403)
		got = rows(call(path, "combined", auth.key, 200))
		if len(got) != tc.remoteCount || got[0][tc.field] == tc.id {
			t.Fatal("restricted account")
		}
		auth.localStatus = 503
		call(path, "combined", auth.key, 503)
		auth.localStatus = 0
		status.Store(502)
		if len(rows(call(path, "combined", auth.key, 200))) != 20 {
			t.Fatal("fallback")
		}
		status.Store(429)
		call(path, "combined", auth.key, 429)
		status.Store(200)
	}
	// Private details remain source-bound and reachable with the same key.
	for _, path := range []string{"/api/v1/channels/" + aid, "/api/v1/channels/" + aid + "/releases", "/api/v1/playlists/" + pid} {
		call(path, "local", auth.key, 200)
		auth.localStatus = 403
		call(path, "local", auth.key, 403)
		auth.localStatus = 0
	}
}

func TestEntitySearchRankingAndCollisions(t *testing.T) {
	m := entitySearchFixture(3)
	s := &library.Store{}
	s.Store(&library.Index{Music: m})
	v, status := (&localMusic{store: s}).view()
	if status != 0 {
		t.Fatal(status)
	}
	for _, tc := range []struct{ q, kind, id, field string }{{"Artist 02", "channel", LocalArtistID("artist-02"), "authorId"}, {"Artist 01 Album", "playlist", LocalAlbumID("album-01"), "playlistId"}} {
		got := v.searchEntities(tc.q, tc.kind, 1)
		if len(got) != 1 || got[0].(map[string]any)[tc.field] != tc.id {
			t.Fatal(got)
		}
	}
	// A collided ID cannot be published, nor can an artist with no playable albums.
	v.albums[LocalAlbumID("album-02")] = ""
	if len(v.searchEntities("Album 02", "playlist", 1)) != 0 || len(v.searchEntities("Artist 02", "channel", 1)) != 0 {
		t.Fatal("collision published")
	}
	v.artists[LocalArtistID("artist-01")] = ""
	if len(v.searchEntities("Artist 01", "channel", 1)) != 0 {
		t.Fatal("collided artist")
	}
}
