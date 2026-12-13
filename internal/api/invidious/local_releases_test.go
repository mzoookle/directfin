package invidious

import (
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCombinedLocalArtistReleases(t *testing.T) {
	const remoteArtist = "UCabcdefghijklmnopqrstuv"
	var calls atomic.Int32
	var scenario atomic.Int32
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(MusicSourceHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credential forwarded")
		}
		w.Header().Set("Content-Type", "application/json")
		mode := scenario.Load()
		if mode == 3 {
			w.WriteHeader(503)
			return
		}
		var data string
		switch r.URL.Path {
		case "/v1/artists":
			if r.URL.Query().Get("q") != "Artist 00" {
				t.Error("unexpected query")
			}
			data = `{"artists":[{"id":"` + remoteArtist + `","name":"Artist 00"}]}`
			if mode == 1 {
				data = `{"artists":[{"id":"` + remoteArtist + `","name":"Artist 00"},{"id":"UCabcdefghijklmnopqrstuX","name":"Artist 00"}]}`
			}
		case "/v1/artist":
			if r.URL.Query().Get("id") != remoteArtist {
				t.Error("wrong artist ID")
			}
			data = `{"artist":{"id":"` + remoteArtist + `","name":"Artist 00"},"albums":[{"id":"MPREb_other","title":"New Album","artist":"Artist 00","artistId":"` + remoteArtist + `"},{"id":"MPREb_owned","title":"Album 00","artist":"Artist 00","artistId":"` + remoteArtist + `"},{"id":"MPREb_wrong","title":"Wrong","artist":"Artist 00","artistId":"UCabcdefghijklmnopqrstuX"}]}`
		case "/v1/album":
			switch r.URL.Query().Get("id") {
			case "MPREb_owned":
				data = `{"album":{"id":"MPREb_owned","title":"Album 00","artist":"Artist 00","artistId":"` + remoteArtist + `","playlistId":"OLAK5uy_owned","trackCount":2},"songs":[{"videoId":"abcdefghijk","title":"Song","artist":"Artist 00","album":"Album 00","durationSeconds":60},{"videoId":"abcdefghij2","title":"Second","artist":"Artist 00","album":"Album 00","durationSeconds":75}]}`
				if mode == 2 {
					data = strings.Replace(data, `"title":"Second"`, `"title":"Wrong"`, 1)
				}
			case "MPREb_other":
				data = `{"album":{"id":"MPREb_other","title":"New Album","artist":"Artist 00","artistId":"` + remoteArtist + `","playlistId":"OLAK5uy_new","trackCount":1},"songs":[{"videoId":"abcdefghij3","title":"New","artist":"Artist 00","album":"New Album","durationSeconds":100}]}`
			default:
				t.Error("unrelated album requested")
				w.WriteHeader(400)
				return
			}
		default:
			t.Error("unexpected catalog route")
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write([]byte(data))
	}))
	defer catalog.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected Invidious request")
		w.WriteHeader(500)
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), CatalogURL: catalog.URL}, auth)
	if err != nil {
		t.Fatal(err)
	}
	m := entitySearchFixture(1)
	al := m.Albums["album-00"]
	second := &library.Track{ID: "second", AlbumID: al.ID, ArtistID: al.ArtistID, Title: "Second", Artist: al.Artist, Album: al.Name, Duration: 75, Size: 100, Path: "/private/second.flac"}
	m.Tracks[second.ID] = second
	al.Tracks = append(al.Tracks, second)
	store := &library.Store{}
	store.Store(&library.Index{Music: m})
	if err = a.EnableLocalMusic(store); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/channels/" + LocalArtistID(al.ArtistID) + "/releases"
	call := func(mode, key, suffix string, status int) []map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", path+suffix, nil)
		r.Header.Set(KeyHeader, key)
		r.Header.Set(CatalogHeader, "music")
		if mode != "" {
			r.Header.Set(MusicSourceHeader, mode)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", mode, w.Code, w.Body.String())
		}
		if status != 200 {
			return nil
		}
		if strings.Contains(w.Body.String(), "/private/") || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("private response policy")
		}
		var result struct {
			Playlists []map[string]any `json:"playlists"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Playlists
	}
	for _, mode := range []string{"local", "remote", ""} {
		if len(call(mode, auth.key, "", 200)) != 1 {
			t.Fatal("unexpected enrichment")
		}
	}
	call("combined", "", "", 401)
	auth.localStatus = 403
	call("combined", auth.key, "", 403)
	auth.localStatus = 0
	if calls.Load() != 0 {
		t.Fatal("unapproved catalog request")
	}
	rows := call("combined", auth.key, "", 200)
	if len(rows) != 3 || rows[0]["playlistId"] != LocalAlbumID(al.ID) || rows[0]["isListed"] != false || rows[1]["playlistId"] != "OLAK5uy_owned" || rows[2]["playlistId"] != "OLAK5uy_new" {
		t.Fatal(rows)
	}
	if calls.Load() != 4 {
		t.Fatal("unexpected request count", calls.Load())
	}
	if len(call("combined", auth.key, "?continuation=1", 200)) != 0 || calls.Load() != 4 {
		t.Fatal("unexpected continuation enrichment")
	}
	for _, mode := range []int32{1, 2, 3} {
		scenario.Store(mode)
		if len(call("combined", auth.key, "", 200)) != 1 {
			t.Fatal("unsafe enrichment", mode)
		}
	}
}
