package server

import (
	"context"
	"crypto/md5"
	"directfin/internal/config"
	"directfin/internal/library"
	"directfin/internal/scanner"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubsonicAdapter(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "Artist", "Album")
	if e := os.MkdirAll(p, 0755); e != nil {
		t.Fatal(e)
	}
	// Synthetic FLAC STREAMINFO and Vorbis comment block, followed by dummy audio.
	stream := make([]byte, 34)
	binary.BigEndian.PutUint64(stream[10:18], uint64(44100)<<44|uint64(44100*120))
	tags := []byte{0, 0, 0, 0, 5, 0, 0, 0}
	for _, s := range []string{"TITLE=Tagged Track", "ARTIST=Tagged Artist", "ALBUM=Tagged Album", "TRACKNUMBER=3", "GENRE=Rock"} {
		tags = binary.LittleEndian.AppendUint32(tags, uint32(len(s)))
		tags = append(tags, s...)
	}
	data := append([]byte("fLaC"), 0, 0, 0, 34)
	data = append(data, stream...)
	data = append(data, 0x84, byte(len(tags)>>16), byte(len(tags)>>8), byte(len(tags)))
	data = append(data, tags...)
	data = append(data, make([]byte, 1000)...)
	file := filepath.Join(p, "01 - Fallback.flac")
	if e := os.WriteFile(file, data, 0644); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(p, "cover.jpg"), []byte("art"), 0644); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(file, filepath.Join(p, "link.flac")); e != nil {
		t.Fatal(e)
	}
	m, e := scanner.ScanMusic(context.Background(), dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	if len(m.Tracks) != 1 || len(m.Albums) != 1 || len(m.Artists) != 1 {
		t.Fatal("wrong counts")
	}
	var tr *library.Track
	for _, tr = range m.Tracks {
	}
	if tr.Title != "Tagged Track" || tr.Artist != "Tagged Artist" || tr.Album != "Tagged Album" || tr.Number != 3 || tr.Duration != 120 {
		t.Fatalf("bad metadata: %+v", tr)
	}
	next, e := scanner.ScanMusic(context.Background(), dir, m)
	if e != nil || next.Tracks[tr.ID].Title != tr.Title {
		t.Fatal("rescan metadata", e)
	}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}, Music: m})
	c := config.Config{Subsonic: true, WebOrigin: "https://arvio.example.net", Username: "media", Password: "test-password", MetricsToken: strings.Repeat("m", 32)}
	monitor := newMonitor(c, store)
	q := url.Values{"u": {"media"}, "t": {}, "s": {"salt"}, "v": {"1.16.1"}, "c": {"test"}, "f": {"json"}}
	hash := md5.Sum([]byte(c.Password + "salt"))
	q.Set("t", hex.EncodeToString(hash[:]))
	req := func(method, cmd string, params url.Values, rangeHeader string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/rest/"+cmd+"?"+params.Encode(), nil)
		r.Header.Set("Origin", c.WebOrigin)
		if rangeHeader != "" {
			r.Header.Set("Range", rangeHeader)
		}
		w := httptest.NewRecorder()
		monitor.ServeHTTP(w, r)
		if c.Subsonic && w.Header().Get("Access-Control-Allow-Origin") != c.WebOrigin {
			t.Fatalf("%s: missing configured CORS origin", cmd)
		}
		return w
	}
	for _, cmd := range []string{"ping.view", "getArtists.view", "getMusicFolders.view", "getAlbumList2.view", "search3.view", "getGenres.view", "getStarred2.view", "getPlaylists.view", "getScanStatus.view"} {
		w := req("GET", cmd, q, "")
		var body map[string]map[string]any
		if json.Unmarshal(w.Body.Bytes(), &body) != nil || body["subsonic-response"]["status"] != "ok" {
			t.Fatalf("%s: %s", cmd, w.Body.String())
		}
	}
	q.Set("id", tr.AlbumID)
	w := req("GET", "getAlbum.view", q, "")
	if !strings.Contains(w.Body.String(), "Tagged Track") {
		t.Fatal(w.Body.String())
	}
	q.Set("id", tr.ID)
	w = req("GET", "stream.view", q, "bytes=0-3")
	if w.Code != 206 || w.Body.String() != "fLaC" || w.Header().Get("Content-Type") != "audio/flac" {
		t.Fatalf("range %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "Content-Range") {
		t.Fatal("range response header not exposed to browser")
	}
	w = req("GET", "getCoverArt.view", q, "")
	if w.Code != 200 || w.Body.String() != "art" {
		t.Fatal("cover", w.Code)
	}
	q.Set("f", "xml")
	w = req("GET", "getGenres.view", q, "")
	var node struct {
		XMLName xml.Name
		Status  string `xml:"status,attr"`
	}
	if xml.Unmarshal(w.Body.Bytes(), &node) != nil || node.Status != "ok" || !strings.Contains(w.Body.String(), ">Rock</genre>") {
		t.Fatal(w.Body.String())
	}
	q.Del("t")
	q.Del("s")
	q.Set("f", "json")
	q.Set("p", "enc:"+hex.EncodeToString([]byte(c.Password)))
	if w = req("GET", "ping", q, ""); !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatal(w.Body.String())
	}
	q.Del("p")
	if w = req("GET", "stream.view", q, ""); !strings.Contains(w.Body.String(), `"code":40`) || strings.Contains(w.Body.String(), "fLaC") {
		t.Fatal("anonymous audio access")
	}
	c.Subsonic = false
	monitor = newMonitor(c, store)
	if w = req("GET", "ping.view", q, ""); w.Code != 404 {
		t.Fatal("disabled adapter exposed")
	}
}
