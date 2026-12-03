package scanner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParallelAndPersistentMusicCache(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	cache := t.TempDir()
	d := filepath.Join(root, "Artist", "Album")
	if e := os.MkdirAll(d, 0700); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 50; i++ {
		if e := os.WriteFile(filepath.Join(d, fmt.Sprintf("%02d - Track.mp3", i)), []byte("test"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	a, e := ScanMusic(ctx, root, nil)
	if e != nil {
		t.Fatal(e)
	}
	var st MusicScanStats
	b, e := ScanMusicWithOptions(ctx, root, nil, 4, &st)
	if e != nil || !reflect.DeepEqual(a, b) || st.Misses != 50 || st.Hits != 0 {
		t.Fatal("parallel mismatch", e, st)
	}
	if e = SaveMusicCache(ctx, cache, root, b); e != nil {
		t.Fatal(e)
	}
	cached, e := LoadMusicCache(cache, root)
	if e != nil {
		t.Fatal(e)
	}
	c, e := ScanMusicWithOptions(ctx, root, cached, 8, &st)
	if e != nil || !reflect.DeepEqual(b, c) || st.Hits != 50 || st.Misses != 0 {
		t.Fatal("cache reuse", e, st)
	}
	p := filepath.Join(d, "00 - Track.mp3")
	os.WriteFile(p, []byte("changed"), 0600)
	os.Remove(filepath.Join(d, "01 - Track.mp3"))
	os.WriteFile(filepath.Join(d, "51 - Track.mp3"), []byte("new"), 0600)
	os.WriteFile(filepath.Join(d, "cover.jpg"), []byte("cover"), 0600)
	c, e = ScanMusicWithOptions(ctx, root, cached, 4, &st)
	if e != nil || len(c.Tracks) != 50 || st.Hits != 48 || st.Misses != 2 {
		t.Fatal("cache invalidation", e, st)
	}
	for _, tr := range c.Tracks {
		if tr.Cover == "" {
			t.Fatal("cover not refreshed")
		}
	}
	if _, e = LoadMusicCache(cache, t.TempDir()); e == nil {
		t.Fatal("wrong root accepted")
	}
	if e = os.WriteFile(filepath.Join(cache, cacheName), []byte("bad json"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = LoadMusicCache(cache, root); e == nil {
		t.Fatal("corrupt cache accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = ScanMusicWithOptions(cancelled, root, nil, 8, &st); e == nil {
		t.Fatal("cancellation ignored")
	}
	if e = SaveMusicCache(cancelled, cache, root, c); e == nil {
		t.Fatal("cancelled cache write")
	}
	if e = SaveMusicCache(ctx, root, root, c); e == nil {
		t.Fatal("cache inside music allowed")
	}
}
