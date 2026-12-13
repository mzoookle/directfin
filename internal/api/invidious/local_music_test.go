package invidious

import (
	"context"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type localTestAuth struct {
	fakeAuthorizer
	localStatus int
}

func (f *localTestAuth) LocalMusicAllowed(ctx context.Context, subject GrantSubject) int {
	if status := f.Validate(ctx, subject); status != 0 {
		return status
	}
	return f.localStatus
}
func TestLocalTrackIDs(t *testing.T) {
	a, b := LocalTrackID("a"), LocalTrackID("b")
	if a == b || !localTrackPattern.MatchString(a) || LocalTrackID("a") != a {
		t.Fatal("unstable or invalid IDs")
	}
	tracks := map[string]*library.Track{"a": {ID: "a"}, "b": {ID: "b"}, "invalid": {ID: "other"}}
	ids := localTrackIDs(tracks, func(string) string { return a })
	if v, ok := ids[a]; !ok || v != "" {
		t.Fatal("collision must fail closed")
	}
}
func TestLocalMusicPlayback(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call: %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, e := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "secret-track.mp3")
	if e = os.WriteFile(file, []byte("0123456789"), 0600); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(file)
	if e != nil {
		t.Fatal(e)
	}
	track := &library.Track{ID: "original-track", Path: file, Size: st.Size(), Modified: st.ModTime().UnixNano(), Title: "Song", Artist: "Artist", Album: "Album", Duration: 60}
	id := LocalTrackID(track.ID)
	path := "/api/v1/videos/" + id
	call := func(method, path, key, byteRange string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		if byteRange != "" {
			r.Header.Set("Range", byteRange)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, strings.Split(path, "?")[0], w.Code, want, w.Body.String())
		}
		return w
	}
	call("GET", path, "", "", 401)
	call("GET", path, auth.key, "", 503)
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{track.ID: track}}})
	auth.localStatus = 403
	call("GET", path, auth.key, "", 403)
	auth.localStatus = 0
	w := call("GET", path, auth.key, "", 200)
	if strings.Contains(w.Body.String(), file) || strings.Contains(w.Body.String(), auth.key) || strings.Contains(w.Body.String(), track.ID) {
		t.Fatal("metadata leaked sensitive data")
	}
	var v struct {
		VideoID         string
		IsListed        bool
		AdaptiveFormats []struct{ URL, Type string }
	}
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.VideoID != id || v.IsListed || len(v.AdaptiveFormats) != 1 || v.AdaptiveFormats[0].Type != "audio/mpeg" {
		t.Fatalf("invalid metadata: %s", w.Body.String())
	}
	u, e := url.Parse(v.AdaptiveFormats[0].URL)
	if e != nil || u.Host != "directfin.example" {
		t.Fatal("invalid URL")
	}
	stream := u.RequestURI()
	if w = call("GET", stream, "", "", 200); w.Body.String() != "0123456789" {
		t.Fatal("incorrect bytes")
	}
	if w = call("GET", stream, "", "bytes=2-4", 206); w.Body.String() != "234" || w.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Fatal("incorrect range")
	}
	if w = call("HEAD", stream, "", "", 200); w.Body.Len() != 0 || w.Header().Get("Content-Length") != "10" {
		t.Fatal("incorrect HEAD")
	}
	call("GET", stream, "wrong-key", "", 401)
	call("GET", stream, "", "bytes=0-1,3-4", 400)
	call("GET", stream+"&df=x", "", "", 400)
	call("GET", "/videoplayback?dfl=invalid", "", "", 401)
	auth.localStatus = 403
	call("GET", stream, "", "", 403)
	auth.localStatus = 0
	auth.revision++
	call("GET", stream, "", "", 401)
	auth.revision--
	auth.key = "new-key"
	call("GET", stream, "", "", 401)
	auth.key = "local-user-key"
	call("GET", "/api/manifest/dash/id/"+id, auth.key, "", 404)
	call("GET", "/api/v1/videos/dfAAAAAAAAB", auth.key, "", 404)
	// A changed file cannot silently reuse an outstanding grant.
	if e = os.WriteFile(file, []byte("changed file"), 0600); e != nil {
		t.Fatal(e)
	}
	call("GET", stream, "", "", 404)
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{}}})
	call("GET", path, auth.key, "", 404)
}
func TestLocalMusicPreviewDenied(t *testing.T) {
	a, e := New(Config{Upstream: "https://invidious.example", PublicURL: "https://directfin.example", Key: testKey})
	if e != nil {
		t.Fatal(e)
	}
	if a.EnableLocalMusic(&library.Store{}) == nil {
		t.Fatal("preview enabled local music")
	}
}
