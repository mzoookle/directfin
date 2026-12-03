package server

import (
	"context"
	"directfin/internal/config"
	"directfin/internal/library"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentReadinessAndRestartCache(t *testing.T) {
	root := t.TempDir()
	c := config.Config{Jellyfin: true, Subsonic: true, Movies: filepath.Join(root, "movies"), TV: filepath.Join(root, "tv"), Music: filepath.Join(root, "music"), CacheDir: t.TempDir(), MusicWorkers: 4, Username: "media", Password: "test-password", MetricsToken: strings.Repeat("m", 32)}
	os.Mkdir(c.Movies, 0700)
	os.Mkdir(c.TV, 0700)
	s := &library.Store{}
	m := newMonitor(c, s)
	refresh := newRefresher(context.Background(), c, s, m)
	req := func(path string, want int) {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+c.MetricsToken)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d want %d", path, w.Code, want)
		}
	}
	if e := refresh(); e == nil {
		t.Fatal("missing music root accepted")
	}
	req("/readyz/video", 200)
	req("/readyz/music", 503)
	req("/readyz", 503)
	os.Mkdir(c.Music, 0700)
	os.WriteFile(filepath.Join(c.Music, "song.mp3"), []byte("sample"), 0600)
	if e := refresh(); e != nil {
		t.Fatal(e)
	}
	req("/readyz", 200)
	req("/readyz/music", 200)
	if m.CacheWrites.Load() != 1 {
		t.Fatal("cache not written")
	}
	old := s.Load()
	os.Remove(c.Movies)
	if e := refresh(); e == nil {
		t.Fatal("missing video accepted")
	}
	if s.Load().Items == nil || s.Load().Music == nil {
		t.Fatal("previous library lost")
	}
	if s.Load() != old {
		t.Fatal("unchanged snapshot replaced")
	}
	s = &library.Store{}
	m = newMonitor(c, s)
	refresh = newRefresher(context.Background(), c, s, m)
	if e := refresh(); e == nil {
		t.Fatal("missing video accepted")
	}
	req("/readyz/video", 503)
	req("/readyz/music", 200)
	req("/readyz", 503)
	if m.CacheLoads.Load() != 1 || m.MusicHits.Load() != 1 {
		t.Fatal("restart did not reuse cache")
	}
}
