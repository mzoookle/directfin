package scanner

import (
	"bytes"
	"directfin/internal/library"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditCachePathValidationAndWriteLimit(t *testing.T) {
	root := t.TempDir()
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.mp3")
	for _, p := range []string{outside, filepath.Join(root, "not-audio.txt")} {
		id := library.ID("music:track:" + p)
		data := cacheData{cacheVersion, root, map[string]*library.Track{id: {ID: id, Path: p, Size: 1}}}
		b, _ := json.Marshal(data)
		if e := os.WriteFile(filepath.Join(dir, cacheName), b, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := LoadMusicCache(dir, root); e == nil {
			t.Fatal("invalid cache record accepted")
		}
	}
	var b bytes.Buffer
	w := &boundedCacheWriter{w: &b, remaining: 4}
	if _, e := w.Write([]byte("12345")); e == nil || b.Len() != 0 {
		t.Fatal("limit not enforced")
	}
	if _, e := w.Write([]byte("1234")); e != nil {
		t.Fatal(e)
	}
	if _, e := w.Write([]byte("5")); e == nil {
		t.Fatal("limit not enforced")
	}
}
