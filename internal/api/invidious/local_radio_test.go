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

func TestCombinedRadio(t *testing.T) {
	const seedRemote = "abcdefghijk"
	const ownedRemote = "abcdefghij2"
	const otherRemote = "abcdefghij3"
	const deniedRemote = "abcdefghij4"
	var catalogCalls, radioCalls, upstreamCalls atomic.Int32
	var unavailable, ambiguous atomic.Bool
	seed := &library.Track{ID: "private-seed", Title: "Seed", Artist: "Artist", Album: "Album", AlbumID: "album", Genre: "Rock", Path: "/private/seed.flac", Size: 100, Duration: 100}
	owned := &library.Track{ID: "private-owned", Title: "Owned", Artist: "Artist", Album: "Album", AlbumID: "album", Genre: "Rock", Path: "/private/owned.flac", Size: 100, Duration: 120}
	other := &library.Track{ID: "private-other", Title: "Neighbor", Artist: "Different", Album: "Different", Genre: "Rock", Path: "/private/neighbor.mp3", Size: 100, Duration: 90}
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		catalogCalls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || strings.Contains(r.URL.RawQuery, "private") {
			t.Error("private data forwarded")
		}
		w.Header().Set("Content-Type", "application/json")
		if unavailable.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/v1/search":
			if r.URL.Query().Get("q") != "Artist Seed" {
				t.Error("unexpected search", r.URL.Query())
			}
			fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":100}`)
			if ambiguous.Load() {
				fmt.Fprint(w, `,{"videoId":"abcdefghij9","title":"Seed","artist":"Artist","album":"Album","durationSeconds":100}`)
			}
			fmt.Fprint(w, `]}`)
		case "/v1/radio":
			radioCalls.Add(1)
			if r.URL.Query().Get("id") != seedRemote {
				t.Error("invalid seed", r.URL.Query())
			}
			fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":100},{"videoId":"abcdefghij2","title":"Owned","artist":"Artist","album":"Album","durationSeconds":122},{"videoId":"abcdefghij3","title":"Remote","artist":"Artist","album":"Another","durationSeconds":90},{"videoId":"abcdefghij3","title":"Remote","artist":"Artist","album":"Another","durationSeconds":90},{"videoId":"abcdefghij4","title":"Restricted","artist":"Artist","album":"Album","durationSeconds":90}]}`)
		default:
			t.Error("unexpected catalog path", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer catalog.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.URL.Path != "/api/v1/videos/"+seedRemote {
			t.Error("unexpected upstream path", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"videoId":"abcdefghijk","title":"Seed","author":"Artist","genre":"Music","isListed":true,"adaptiveFormats":[{"url":"/videoplayback?sig=audio","type":"audio/mp4"}],"recommendedVideos":[{"videoId":"abcdefghij2","title":"Canonical owned","lengthSeconds":122},{"videoId":"abcdefghij3","title":"Canonical remote","lengthSeconds":90},{"videoId":"abcdefghij4","title":"Restricted","isListed":false}]}`)
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, e := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), CatalogURL: catalog.URL}, auth)
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{seed.ID: seed, owned.ID: owned, other.ID: other}}})
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	call := func(id, mode, key string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/videos/"+id, nil)
		r.Header.Set(KeyHeader, key)
		r.Header.Set("Cookie", "secret")
		r.Header.Set("Authorization", "secret")
		if mode != "" {
			r.Header.Set(CatalogHeader, "music")
			r.Header.Set(MusicSourceHeader, mode)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s %d: %s", id, mode, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "/private/") || strings.Contains(w.Body.String(), "private-owned") {
			t.Fatal("path/id leak")
		}
		var m map[string]any
		if json.Unmarshal(w.Body.Bytes(), &m) != nil {
			t.Fatal("invalid JSON")
		}
		return m
	}
	rows := func(m map[string]any) []any { r, _ := m["recommendedVideos"].([]any); return r }
	ids := func(m map[string]any) string {
		var out []string
		for _, r := range rows(m) {
			out = append(out, stringField(r.(map[string]any), "videoId"))
		}
		return strings.Join(out, ",")
	}
	seedID, ownedID, otherID := LocalTrackID(seed.ID), LocalTrackID(owned.ID), LocalTrackID(other.ID)
	call(seedID, "combined", "", 401)
	if got := ids(call(seedID, "local", auth.key, 200)); got != ownedID+","+otherID {
		t.Fatal(got)
	}
	if catalogCalls.Load() != 0 || upstreamCalls.Load() != 0 {
		t.Fatal("local-only network")
	}
	if got := ids(call(seedID, "combined", auth.key, 200)); got != ownedID+","+otherRemote+","+deniedRemote+","+otherID {
		t.Fatal(got)
	} // sidecar-only candidates are verified separately by the client
	if radioCalls.Load() != 1 || upstreamCalls.Load() != 0 {
		t.Fatal("unexpected calls")
	}
	m := call(seedRemote, "combined", auth.key, 200)
	if got := ids(m); got != ownedID+","+otherRemote {
		t.Fatal(got)
	}
	if rows(m)[0].(map[string]any)["isListed"] != false || rows(m)[1].(map[string]any)["title"] != "Canonical remote" {
		t.Fatal(m)
	}
	if f := m["adaptiveFormats"].([]any)[0].(map[string]any); !strings.HasPrefix(stringField(f, "url"), "https://directfin.example/videoplayback?df=") {
		t.Fatal("playback grant lost")
	}
	before := catalogCalls.Load()
	for _, mode := range []string{"", "remote", "local"} {
		if got := ids(call(seedRemote, mode, auth.key, 200)); got != ownedRemote+","+otherRemote+","+deniedRemote {
			t.Fatal(got)
		}
	}
	if catalogCalls.Load() != before {
		t.Fatal("non-combined remote seed contacted sidecar")
	}
	auth.localStatus = 403
	call(seedID, "combined", auth.key, 403)
	if got := ids(call(seedRemote, "combined", auth.key, 200)); got != ownedRemote+","+otherRemote+","+deniedRemote {
		t.Fatal(got)
	}
	if catalogCalls.Load() != before {
		t.Fatal("restricted account contacted catalog")
	}
	auth.localStatus = 0
	unavailable.Store(true)
	if got := ids(call(seedID, "combined", auth.key, 200)); got != ownedID+","+otherID {
		t.Fatal(got)
	}
	if got := ids(call(seedRemote, "combined", auth.key, 200)); got != ownedRemote+","+otherRemote+","+deniedRemote {
		t.Fatal(got)
	}
	unavailable.Store(false)
	ambiguous.Store(true)
	before = radioCalls.Load()
	if got := ids(call(seedID, "combined", auth.key, 200)); got != ownedID+","+otherID {
		t.Fatal(got)
	}
	if radioCalls.Load() != before {
		t.Fatal("ambiguous seed used")
	}
}

func TestRadioAmbiguousOwnedRecording(t *testing.T) {
	a := &library.Track{ID: "a", Title: "Song", Artist: "Artist", Album: "Album", Duration: 60, Path: "/a.flac", Size: 1}
	b := *a
	b.ID = "b"
	b.Path = "/b.mp3"
	m := &library.Music{Tracks: map[string]*library.Track{"a": a, "b": &b}}
	v := &localView{music: m, tracks: localTrackIDs(m.Tracks, LocalTrackID)}
	songs := []catalogSong{{ID: "abcdefghijk", Title: "Song", Artist: "Artist", Album: "Album", Duration: 62}}
	if len(v.radioMatches(songs)) != 0 {
		t.Fatal("ambiguous local match")
	}
	delete(m.Tracks, "b")
	if v.radioMatches(songs)[songs[0].ID] != a {
		t.Fatal("unique match rejected")
	}
	songs[0].Album = "Other"
	if len(v.radioMatches(songs)) != 0 {
		t.Fatal("different album matched")
	}
}
