package server

import (
	"bytes"
	"context"
	"directfin/internal/config"
	"directfin/internal/library"
	"directfin/internal/scanner"
	"encoding/binary"
	"image"
	"image/png"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSubsonicEmbeddedCover(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Artist", "Album")
	if e := os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	var im bytes.Buffer
	if e := png.Encode(&im, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	art := im.Bytes()
	block := func(kind uint32, mime string, data []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, kind)
		b = binary.BigEndian.AppendUint32(b, uint32(len(mime)))
		b = append(b, mime...)
		b = append(b, make([]byte, 20)...)
		b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
		return append(b, data...)
	}
	s := make([]byte, 34)
	binary.BigEndian.PutUint64(s[10:18], uint64(96000)<<44|1<<41|23<<36|96000*120)
	data := append([]byte("fLaC\x00\x00\x00\x22"), s...)
	for i, b := range [][]byte{block(4, "image/png", art), block(3, "image/png", art), block(3, "-->", []byte("https://example.org"))} {
		k := byte(6)
		if i == 2 {
			k |= 128
		}
		data = append(data, k, byte(len(b)>>16), byte(len(b)>>8), byte(len(b)))
		data = append(data, b...)
	}
	file := filepath.Join(dir, "01 - Song.flac")
	if e := os.WriteFile(file, data, 0644); e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	scan := func(prev *library.Music) *library.Music {
		m, e := scanner.ScanMusic(context.Background(), root, prev)
		if e != nil {
			t.Fatal(e)
		}
		store.Store(&library.Index{Items: map[string]*library.Item{}, Music: m})
		return m
	}
	m := scan(nil)
	var tr *library.Track
	for _, tr = range m.Tracks {
	}
	if tr == nil || tr.Picture.Rank != 3 || tr.SampleRate != 96000 || tr.BitDepth != 24 || tr.Channels != 2 {
		t.Fatalf("bad track %+v", tr)
	}
	monitor := newMonitor(config.Config{Subsonic: true, Username: "media", Password: "test-password", MetricsToken: strings.Repeat("m", 32)}, store)
	req := func(method, cmd, id, rangeHeader string, auth bool) *httptest.ResponseRecorder {
		q := url.Values{"id": {id}, "f": {"json"}}
		if auth {
			q.Set("u", "media")
			q.Set("p", "test-password")
		}
		r := httptest.NewRequest(method, "/rest/"+cmd+".view?"+q.Encode(), nil)
		if rangeHeader != "" {
			r.Header.Set("Range", rangeHeader)
		}
		w := httptest.NewRecorder()
		monitor.ServeHTTP(w, r)
		return w
	}
	for _, id := range []string{tr.ID, tr.AlbumID, tr.ArtistID} {
		w := req("GET", "getCoverArt", id, "", true)
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), art) {
			t.Fatalf("cover %s: %d", id, w.Code)
		}
	}
	w := req("GET", "getCoverArt", tr.ID, "bytes=0-7", true)
	if w.Code != 206 || !bytes.Equal(w.Body.Bytes(), art[:8]) {
		t.Fatal("range cover")
	}
	w = req("HEAD", "getCoverArt", tr.ID, "", true)
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal("HEAD cover")
	}
	w = req("GET", "getSong", tr.ID, "", true)
	for _, s := range []string{`"coverArt":`, `"samplingRate":96000`, `"bitDepth":24`, `"channelCount":2`} {
		if !strings.Contains(w.Body.String(), s) {
			t.Fatalf("missing %s: %s", s, w.Body.String())
		}
	}
	w = req("GET", "getCoverArt", tr.ID, "", false)
	if !strings.Contains(w.Body.String(), `"code":40`) {
		t.Fatal("anonymous image")
	}
	cover := filepath.Join(dir, "cover.png")
	if e := os.WriteFile(cover, []byte("local"), 0644); e != nil {
		t.Fatal(e)
	}
	m = scan(m)
	w = req("GET", "getCoverArt", tr.AlbumID, "", true)
	if w.Body.String() != "local" {
		t.Fatal("local priority")
	}
	if e := os.Remove(cover); e != nil {
		t.Fatal(e)
	}
	scan(m)
	now := time.Now().Add(time.Second)
	if e := os.Chtimes(file, now, now); e != nil {
		t.Fatal(e)
	}
	w = req("GET", "getCoverArt", tr.ID, "", true)
	if w.Code != 404 {
		t.Fatal("stale offsets accepted")
	}
}
