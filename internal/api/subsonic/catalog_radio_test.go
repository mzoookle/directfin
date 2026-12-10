package subsonic

import (
	"context"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCatalogRadio(t *testing.T) {
	var radioCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credential leak")
		}
		switch r.URL.Path {
		case "/v1/search":
			if r.URL.Query().Get("q") != "Artist Seed" {
				t.Error("unexpected search")
			}
			fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120},{"videoId":"abcdefghij9","title":"Seed (Live)","artist":"Artist","album":"Album","durationSeconds":120}]}`)
		case "/v1/radio":
			radioCalls.Add(1)
			if r.URL.Query().Get("id") != "abcdefghijk" {
				t.Error("wrong seed")
			}
			fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120},{"videoId":"abcdefghij2","title":"Next","artist":"Artist","album":"Album","durationSeconds":151},{"videoId":"abcdefghij3","title":"Next","artist":"Artist","album":"Album","durationSeconds":151},{"videoId":"bad","title":"Invalid","artist":"Artist","durationSeconds":120},{"videoId":"abcdefghij4","title":"Next (Live)","artist":"Artist","album":"Album","durationSeconds":160}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	seed := &library.Track{ID: "seed", Title: "Seed", Artist: "Artist", Album: "Album", Duration: 120}
	local := &library.Track{ID: "local", Title: "Next", Artist: "Artist", Album: "Album", Duration: 150}
	m := &library.Music{Tracks: map[string]*library.Track{"seed": seed, "local": local}}
	p := NewRemoteMusic(srv.URL, "fallback", srv.URL)
	for _, id := range []string{"seed", "yt:abcdefghijk"} {
		rows, err := p.Radio(context.Background(), id, m, 30)
		if err != nil || len(rows) != 2 || rows[0].Local != local || rows[1].Remote.ID != "yt:abcdefghij4" || rows[1].Local != nil {
			t.Fatalf("radio %+v %v", rows, err)
		}
		if rows[1].RemoteSong()["catalogSource"] != "ytmusicapi" {
			t.Fatal("catalog metadata missing")
		}
		if _, ok := p.catalog.lookup("abcdefghij4"); !ok {
			t.Fatal("metadata not cached")
		}
	}
	rows, err := p.Radio(context.Background(), "seed", m, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("count: %+v %v", rows, err)
	}
	before := radioCalls.Load()
	if _, err := p.Radio(context.Background(), "yt:../bad", m, 20); err == nil {
		t.Fatal("invalid seed accepted")
	}
	if rows, err := p.Radio(context.Background(), "seed", m, 0); err != nil || len(rows) != 0 {
		t.Fatal("zero count")
	}
	if radioCalls.Load() != before {
		t.Fatal("unexpected request")
	}
	var disabled *RemoteMusic
	if _, err := disabled.Radio(context.Background(), "seed", m, 20); err == nil {
		t.Fatal("disabled accepted")
	}
}

func TestCatalogRadioAmbiguousAndUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/search" {
			fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120},{"videoId":"abcdefghij2","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120}]}`)
			return
		}
		http.Error(w, "unavailable", 503)
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined", srv.URL)
	m := &library.Music{Tracks: map[string]*library.Track{"seed": {ID: "seed", Title: "Seed", Artist: "Artist", Album: "Album", Duration: 120}}}
	for _, id := range []string{"seed", "yt:abcdefghijk"} {
		if rows, err := p.Radio(context.Background(), id, m, 30); err == nil || len(rows) != 0 {
			t.Fatal("unexpected radio success", rows, err)
		}
	}
}
