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

func TestLocalSearchModes(t *testing.T) {
	var calls, catalogCalls atomic.Int32
	var status atomic.Int32
	status.Store(200)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(MusicSourceHeader) != "" || r.Header.Get(CatalogHeader) != "" {
			t.Error("client header forwarded")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(int(status.Load()))
		if status.Load() == 200 {
			fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghijk","title":"Song","author":"Artist","lengthSeconds":60},{"type":"video","videoId":"abcdefghij2","title":"Song (Live)","author":"Artist","lengthSeconds":60}]`)
		} else {
			fmt.Fprint(w, `{"error":"upstream unavailable"}`)
		}
	}))
	defer upstream.Close()
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		catalogCalls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(MusicSourceHeader) != "" {
			t.Error("client header forwarded")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Song","artist":"Artist","album":"Album","durationSeconds":61}]}`)
	}))
	defer catalog.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, e := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), CatalogURL: catalog.URL}, auth)
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	track := &library.Track{ID: "original-track", Title: "Song", Artist: "Artist", Album: "Album", Path: "/private/file.flac", Size: 100, Duration: 60}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{track.ID: track, "bad": {ID: "bad", Title: "Song", Artist: "Artist", Path: "/private/file.exe", Size: 1, Duration: 60}}}})
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	call := func(path, key, mode, catalogHeader string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		if mode != "" {
			r.Header.Set(MusicSourceHeader, mode)
		}
		if catalogHeader != "" {
			r.Header.Set(CatalogHeader, catalogHeader)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", mode, path, w.Code, want, w.Body.String())
		}
		return w
	}
	path := "/api/v1/search?q=Artist+Song&type=video"
	rows := func(w *httptest.ResponseRecorder) []map[string]any {
		t.Helper()
		var out []map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	id := LocalTrackID(track.ID)
	call(path, "", "local", "music", 401)
	w := call(path, auth.key, "local", "music", 200)
	got := rows(w)
	if len(got) != 1 || got[0]["videoId"] != id || got[0]["isListed"] != false || strings.Contains(w.Body.String(), "/private/") || strings.Contains(w.Body.String(), track.ID) || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(w.Body.String())
	}
	if len(rows(call(path+"&page=2", auth.key, "local", "music", 200))) != 0 {
		t.Fatal("page 2")
	}
	call(path+"&sort=relevance", auth.key, "local", "music", 400)
	call(path, auth.key, "invalid", "music", 400)
	call(path, auth.key, "local", "", 400)
	if len(rows(call("/api/v1/search?q=missing&type=video", auth.key, "local", "music", 200))) != 0 {
		t.Fatal("unexpected match")
	}
	if len(rows(call("/api/v1/search?q=Artist&type=channel", auth.key, "local", "music", 200))) != 0 {
		t.Fatal("unexpected local channel")
	}
	call(path+"&q=other", auth.key, "local", "music", 400)
	call("/api/v1/search/suggestions?q=private", auth.key, "local", "music", 200)
	if calls.Load() != 0 || catalogCalls.Load() != 0 {
		t.Fatal("local search contacted upstream")
	}
	got = rows(call(path, auth.key, "combined", "music", 200))
	if len(got) != 2 || got[0]["videoId"] != id || got[1]["videoId"] != "abcdefghij2" {
		t.Fatal(got)
	}
	for _, mode := range []string{"", "remote"} {
		got = rows(call(path, auth.key, mode, "music", 200))
		if len(got) != 2 || got[0]["videoId"] == id {
			t.Fatal(got)
		}
	}
	call(path, auth.key, "combined", "", 400)
	call(path, auth.key, "local", "", 400)
	got = rows(call(path, auth.key, "", "", 200))
	if len(got) != 2 || got[0]["videoId"] == id {
		t.Fatal(got)
	}
	got = rows(call(path+"&page=2", auth.key, "combined", "music", 200))
	if len(got) != 2 || got[0]["videoId"] == id {
		t.Fatal(got)
	}
	auth.localStatus = 403
	call(path, auth.key, "local", "music", 403)
	got = rows(call(path, auth.key, "combined", "music", 200))
	if len(got) != 2 || got[0]["videoId"] == id {
		t.Fatal(got)
	}
	auth.localStatus = 503
	call(path, auth.key, "combined", "music", 503)
	auth.localStatus = 0
	status.Store(502)
	got = rows(call(path, auth.key, "combined", "music", 200))
	if len(got) != 1 || got[0]["videoId"] != id {
		t.Fatal(got)
	}
	status.Store(429)
	call(path, auth.key, "combined", "music", 429)
	status.Store(403)
	call(path, auth.key, "combined", "music", 502)
}

func TestLocalSearchPaginationAndRecordingMatch(t *testing.T) {
	music := &library.Music{Tracks: map[string]*library.Track{}}
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("track-%02d", i)
		music.Tracks[id] = &library.Track{ID: id, Title: id, Artist: "Artist", Album: "Album", Duration: 60, Size: 1, Path: "/x.mp3"}
	}
	v := &localView{music: music, tracks: localTrackIDs(music.Tracks, LocalTrackID)}
	first, second := v.searchTracks("artist", 1), v.searchTracks("artist", 2)
	if len(first) != 20 || len(second) != 5 || first[0].(map[string]any)["title"] != "track-00" || second[0].(map[string]any)["title"] != "track-20" {
		t.Fatal(first, second)
	}
	a := recordingKey{"song", "artist", "album", 60}
	if !sameRecording(a, recordingKey{"song", "artist", "album", 63}) || sameRecording(a, recordingKey{"song", "artist", "other", 60}) || sameRecording(a, recordingKey{"song (live)", "artist", "album", 60}) || sameRecording(a, recordingKey{"song", "artist", "album", 64}) {
		t.Fatal("unsafe deduplication")
	}
}
