package invidious

import (
	"context"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const reconcilePlaylist = "OLAK5uy_reconcile"
const reconcileArtist = "UCabcdefghijklmnopqrstuv"

func reconciliationFixture() (*library.Music, discoveryAlbum, []catalogSong) {
	al := &library.Album{ID: "local-album", Name: "Album", Artist: "Artist", Year: 2000}
	m := &library.Music{Albums: map[string]*library.Album{al.ID: al}, Tracks: map[string]*library.Track{}}
	songs := []catalogSong{
		{ID: "abcdefghijk", Title: "First", Artist: "Artist", Album: "Album", Duration: 100, Number: 1},
		{ID: "abcdefghij2", Title: "Second", Artist: "Artist", Album: "Album", Duration: 110, Number: 2},
		{ID: "abcdefghij3", Title: "Third", Artist: "Artist", Album: "Album", Duration: 120, Number: 3},
	}
	for _, i := range []int{0, 2} {
		s := songs[i]
		t := &library.Track{ID: "local-" + s.Title, Title: s.Title, Artist: s.Artist, Album: s.Album, AlbumID: al.ID, Number: s.Number, Disc: 1, Duration: s.Duration + 1, Size: 100, Path: "/private/" + s.Title + ".flac"}
		m.Tracks[t.ID] = t
		al.Tracks = append(al.Tracks, t)
	}
	return m, discoveryAlbum{ID: "MPREb_reconcile", PlaylistID: reconcilePlaylist, ArtistID: reconcileArtist, Title: "Album", Artist: "Artist", Year: 2000, TrackCount: 3}, songs
}

func TestReconcileAlbumAcrossModes(t *testing.T) {
	m, album, songs := reconciliationFixture()
	const canonical = `{"playlistId":"OLAK5uy_reconcile","title":"Album","author":"Artist","authorId":"UCabcdefghijklmnopqrstuv","videoCount":3,"isListed":true,"videos":[{"videoId":"abcdefghijk","title":"First","lengthSeconds":100,"index":0,"indexId":"entry1"},{"videoId":"abcdefghij2","title":"Second","lengthSeconds":110,"index":1},{"videoId":"abcdefghij3","title":"Third","lengthSeconds":120,"index":2}]}`
	response := canonical
	upstreamStatus := 200
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(MusicSourceHeader) != "" || r.Header.Get(CatalogHeader) != "" {
			t.Error("private headers forwarded")
		}
		if r.URL.Path != "/api/v1/playlists/"+reconcilePlaylist {
			t.Errorf("unexpected upstream request %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(upstreamStatus)
		_, _ = w.Write([]byte(response))
	}))
	defer upstream.Close()
	var catalogCalls atomic.Int32
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		catalogCalls.Add(1)
		if r.URL.Path != "/v1/album" || r.URL.Query().Get("id") != album.ID {
			t.Error("unexpected catalog request")
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"album": album, "songs": songs})
	}))
	defer catalog.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, e := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), CatalogURL: catalog.URL}, auth)
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	store.Store(&library.Index{Music: m})
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	call := func(mode, key, suffix string, want int) []map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/playlists/"+reconcilePlaylist+suffix, nil)
		r.Header.Set(KeyHeader, key)
		r.Header.Set(CatalogHeader, "music")
		if mode != "" {
			r.Header.Set(MusicSourceHeader, mode)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", mode, w.Code, w.Body.String())
		}
		if want != 200 {
			return nil
		}
		if strings.Contains(w.Body.String(), "/private/") || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("private path or caching")
		}
		var result struct {
			ID     string           `json:"playlistId"`
			Count  int              `json:"videoCount"`
			Videos []map[string]any `json:"videos"`
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID != reconcilePlaylist || result.Count != 3 || len(result.Videos) != 3 {
			t.Fatal(w.Body.String())
		}
		return result.Videos
	}
	assertRemote := func(rows []map[string]any) {
		t.Helper()
		for i, row := range rows {
			if row["videoId"] != songs[i].ID {
				t.Fatalf("unexpected substitution: %v", rows)
			}
		}
	}
	call("combined", "", "", 401)
	assertRemote(call("combined", auth.key, "", 200)) // cache miss
	if a.catalog.albumRow(context.Background(), album.ID) == nil {
		t.Fatal("album discovery failed")
	}
	rows := call("combined", auth.key, "?page=1", 200)
	if rows[0]["videoId"] != LocalTrackID("local-First") || rows[0]["isListed"] != false || rows[0]["index"] != float64(0) || rows[0]["indexId"] != "entry1" || rows[1]["videoId"] != songs[1].ID || rows[2]["videoId"] != LocalTrackID("local-Third") || rows[2]["isListed"] != false {
		t.Fatal(rows)
	}
	for _, mode := range []string{"local", "remote", ""} {
		assertRemote(call(mode, auth.key, "", 200))
	}
	assertRemote(call("combined", auth.key, "?page=2", 200))
	assertRemote(call("combined", auth.key, "?fields=videos", 200))
	auth.localStatus = 403
	assertRemote(call("combined", auth.key, "", 200))
	auth.localStatus = 0
	response = strings.Replace(canonical, `"lengthSeconds":100`, `"lengthSeconds":150`, 1)
	assertRemote(call("combined", auth.key, "", 200))
	response = strings.Replace(canonical, `"videoId":"abcdefghij2"`, `"videoId":"abcdefghij3"`, 1)
	rows = call("combined", auth.key, "", 200)
	if rows[0]["videoId"] != songs[0].ID || rows[2]["videoId"] != songs[2].ID {
		t.Fatal("substituted mismatched membership")
	}
	response = canonical
	upstreamStatus = 502
	assertRemote(call("combined", auth.key, "", 200))
	upstreamStatus = 200 // cached recovery remains remote
	response = strings.Replace(canonical, `"isListed":true`, `"isListed":false`, 1)
	assertRemote(call("combined", auth.key, "", 200))
	response = canonical
	assertRemote(call("combined", auth.key, "", 200)) // restricted result evicted cache
	if catalogCalls.Load() != 1 {
		t.Fatal("reconciliation issued a catalog request")
	}
}

func TestReconcileAlbumMatchingEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*library.Music, *discoveryAlbum, []catalogSong)
	}{
		{"different year", func(m *library.Music, a *discoveryAlbum, s []catalogSong) { a.Year = 2001 }},
		{"multidisc", func(m *library.Music, a *discoveryAlbum, s []catalogSong) { m.Tracks["local-Third"].Disc = 2 }},
		{"wrong position", func(m *library.Music, a *discoveryAlbum, s []catalogSong) { m.Tracks["local-Third"].Number = 2 }},
		{"wrong duration", func(m *library.Music, a *discoveryAlbum, s []catalogSong) { m.Tracks["local-Third"].Duration += 8 }},
		{"different version", func(m *library.Music, a *discoveryAlbum, s []catalogSong) { m.Tracks["local-Third"].Title += " (Live)" }},
		{"duplicate position", func(m *library.Music, a *discoveryAlbum, s []catalogSong) { m.Tracks["local-Third"].Number = 1 }},
		{"one track", func(m *library.Music, a *discoveryAlbum, s []catalogSong) {
			m.Albums["local-album"].Tracks = m.Albums["local-album"].Tracks[:1]
		}},
		{"ambiguous owned editions", func(m *library.Music, a *discoveryAlbum, s []catalogSong) {
			other := *m.Albums["local-album"]
			other.ID = "another"
			other.Tracks = nil
			for _, t := range m.Albums["local-album"].Tracks {
				copy := *t
				copy.ID += "-copy"
				copy.AlbumID = other.ID
				m.Tracks[copy.ID] = &copy
				other.Tracks = append(other.Tracks, &copy)
			}
			m.Albums[other.ID] = &other
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, a, s := reconciliationFixture()
			tc.change(m, &a, s)
			store := &library.Store{}
			store.Store(&library.Index{Music: m})
			v, status := (&localMusic{store: store}).view()
			if status != 0 {
				t.Fatal(status)
			}
			if got := v.matchingAlbumTracks(cachedAlbum{Album: a, Songs: s}); got != nil {
				t.Fatal("unexpected match", got)
			}
		})
	}
}
