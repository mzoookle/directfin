package subsonic

import (
	"context"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLocalLyricsCatalogFallback(t *testing.T) {
	const correct = `{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120}`
	const alternative = `{"videoId":"abcdefghij2","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120}`
	const wrongAlbum = `{"videoId":"abcdefghij3","title":"Seed","artist":"Artist","album":"Other","durationSeconds":120}`
	const wrongDuration = `{"videoId":"abcdefghij4","title":"Seed","artist":"Artist","album":"Album","durationSeconds":125}`
	const live = `{"videoId":"abcdefghij5","title":"Seed (Live)","artist":"Artist","album":"Album","durationSeconds":120}`
	for _, tc := range []struct {
		name, songs, lyrics string
		local               bool
		search, fetch       int32
		want                int
		synced              bool
	}{
		{"timed", strings.Join([]string{wrongAlbum, wrongDuration, live, correct}, ","), `{"synced":true,"source":"Fixture","lines":[{"start":1000,"value":"Original sample"}]}`, false, 1, 1, 1, true},
		{"plain", correct, `{"synced":false,"lines":[{"value":"Original sample"}]}`, false, 1, 1, 1, false},
		{"local priority", correct, `{}`, true, 0, 0, 1, true},
		{"ambiguous", correct + "," + alternative, `{}`, false, 1, 0, 0, false},
		{"no match", wrongAlbum + "," + wrongDuration + "," + live, `{}`, false, 1, 0, 0, false},
		{"empty lyrics", correct, `{"lines":[]}`, false, 1, 1, 0, false},
		{"malformed lyrics", correct, `{"synced":true,"lines":[{"value":"Original sample"}]}`, false, 1, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var searches, fetches atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/search":
					searches.Add(1)
					if r.URL.Query().Get("q") != "Artist Seed" {
						t.Error("unexpected search query")
					}
					fmt.Fprint(w, `{"songs":[`+tc.songs+`]}`)
				case "/v1/lyrics":
					fetches.Add(1)
					if r.URL.Query().Get("id") != "abcdefghijk" {
						t.Error("wrong recording")
					}
					fmt.Fprint(w, tc.lyrics)
				default:
					t.Error("unexpected upstream request")
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			dir := t.TempDir()
			path := filepath.Join(dir, "01 - Seed.mp3")
			if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.local {
				if err := os.WriteFile(filepath.Join(dir, "01 - Seed.lrc"), []byte("[00:01.00]Original local sample"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			m := &library.Music{Tracks: map[string]*library.Track{"local": {ID: "local", Title: "Seed", Artist: "Artist", Album: "Album", Duration: 120, Path: path}}}
			p := NewRemoteMusic(srv.URL, "fallback", srv.URL)
			l := p.LyricsFor(context.Background(), "local", m)
			if len(l.Lines) != tc.want || l.Synced != tc.synced {
				t.Fatalf("unexpected lyrics: %+v", l)
			}
			if tc.want > 0 && !tc.local && !strings.HasPrefix(l.Source, "YouTube Music fallback") {
				t.Fatal("missing fallback attribution")
			}
			if tc.name == "timed" && l.Source != "YouTube Music fallback · Fixture" {
				t.Fatal("lost attribution")
			}
			if searches.Load() != tc.search || fetches.Load() != tc.fetch {
				t.Fatalf("calls search=%d lyrics=%d", searches.Load(), fetches.Load())
			}
			var disabled *RemoteMusic
			if l := disabled.LyricsFor(context.Background(), "local", m); len(l.Lines) != map[bool]int{true: 1, false: 0}[tc.local] {
				t.Fatal("disabled catalog changed local behavior")
			}
		})
	}
}
