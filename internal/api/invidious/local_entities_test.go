package invidious

import (
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalEntities(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call: %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	a, e := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}})
	if e != nil {
		t.Fatal(e)
	}
	auth := a.auth.(*localTestAuth)
	cover := filepath.Join(t.TempDir(), "secret-cover.jpg")
	jpeg := []byte("\xff\xd8\xff\xe0picture")
	if e = os.WriteFile(cover, jpeg, 0600); e != nil {
		t.Fatal(e)
	}
	ar := &library.Artist{ID: "artist", Name: "Artist"}
	al := &library.Album{ID: "album", ArtistID: ar.ID, Name: "Album", Artist: ar.Name, Cover: cover}
	ar.Albums = []*library.Album{al}
	one := &library.Track{ID: "one", AlbumID: al.ID, ArtistID: ar.ID, Title: "First", Artist: ar.Name, Album: al.Name, Path: "/private/one.flac", Duration: 10, Size: 100, Disc: 1, Number: 1}
	two := &library.Track{ID: "two", AlbumID: al.ID, ArtistID: ar.ID, Title: "Second", Artist: "Guest", Album: al.Name, Path: "/private/two.mp3", Duration: 10, Size: 100, Disc: 2, Number: 1}
	bad := &library.Track{ID: "bad", AlbumID: al.ID, Path: "/private/bad.exe", Title: "Bad", Duration: 10, Size: 100}
	al.Tracks = []*library.Track{two, bad, one, one}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{one.ID: one, two.ID: two, bad.ID: bad}, Albums: map[string]*library.Album{al.ID: al}, Artists: map[string]*library.Artist{ar.ID: ar}}})
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	aid, pid := LocalArtistID(ar.ID), LocalAlbumID(al.ID)
	if !localArtistPattern.MatchString(aid) || !localAlbumPattern.MatchString(pid) || len(aid) != 24 || aid == LocalArtistID("other") {
		t.Fatal("invalid aliases")
	}
	call := func(path, key string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d want %d: %s", path, w.Code, status, w.Body.String())
		}
		return w
	}
	object := func(path string) map[string]any {
		t.Helper()
		w := call(path, auth.key, 200)
		if strings.Contains(w.Body.String(), "/private/") || strings.Contains(w.Body.String(), cover) {
			t.Fatal("path exposed")
		}
		var m map[string]any
		if json.Unmarshal(w.Body.Bytes(), &m) != nil {
			t.Fatal("invalid JSON")
		}
		return m
	}
	ap := "/api/v1/playlists/" + pid
	cp := "/api/v1/channels/" + aid
	ip := localArtPrefix + pid
	for _, p := range []string{ap, cp, cp + "/releases", ip} {
		call(p, "", 401)
		auth.localStatus = 403
		call(p, auth.key, 403)
		auth.localStatus = 0
	}
	m := object(ap)
	if m["isListed"] != false || m["playlistId"] != pid || m["videoCount"] != float64(2) || m["playlistThumbnail"] != ip {
		t.Fatal(m)
	}
	rows := m["videos"].([]any)
	first := rows[0].(map[string]any)
	second := rows[1].(map[string]any)
	if first["videoId"] != LocalTrackID(one.ID) || first["authorId"] != aid || second["videoId"] != LocalTrackID(two.ID) || second["authorId"] != nil || first["index"] != float64(0) {
		t.Fatal(rows)
	}
	if first["musicMetadata"].(map[string]any)["albumPlaylistId"] != pid {
		t.Fatal(first)
	}
	if len(object(ap + "?page=2")["videos"].([]any)) != 0 || object(cp + "?fields=author")["authorId"] != aid || len(object(cp + "/releases")["playlists"].([]any)) != 1 || len(object(cp + "/videos?sort_by=popular")["videos"].([]any)) != 2 {
		t.Fatal("bad browse")
	}
	if w := call(ip, auth.key, 200); w.Body.String() != string(jpeg) || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("invalid artwork")
	}
	call(ip+"?url=https://evil.example", auth.key, 400)
	call(ap+"?page=0", auth.key, 400)
	call(ap+"?page=1&page=2", auth.key, 400)
	call(cp+"/shorts", auth.key, 404)
	call("/api/v1/playlists/"+LocalAlbumID("missing"), auth.key, 404)
	if e = os.Remove(cover); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink("/etc/passwd", cover); e != nil {
		t.Fatal(e)
	}
	call(ip, auth.key, 404)
	store.Store(&library.Index{Music: &library.Music{}})
	call(ap, auth.key, 404)
	call(ip, auth.key, 404)
}
func TestLocalEntityCollision(t *testing.T) {
	m := map[string]*library.Artist{"a": {ID: "a"}, "b": {ID: "b"}, "bad": nil}
	ids := entityIDs(m, func(string) string { return "collision" }, func(a *library.Artist) string {
		if a == nil {
			return ""
		}
		return a.ID
	})
	if v, ok := ids["collision"]; !ok || v != "" || len(ids) != 1 {
		t.Fatal(ids)
	}
}

func TestLocalEmbeddedArtwork(t *testing.T) {
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "local-user-key", revision: 1}}
	a, e := NewMultiuser(Config{Upstream: "https://invidious.example", PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "track.flac")
	pic := []byte("\xff\xd8\xff\xe0cover")
	data := append([]byte("prefix"), pic...)
	if e = os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	track := &library.Track{ID: "track", Path: path, Title: "Song", Size: st.Size(), Modified: st.ModTime().UnixNano(), Duration: 20, Picture: library.Picture{Offset: 6, Length: int64(len(pic)), MIME: "image/jpeg"}}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{track.ID: track}}})
	if e = a.EnableLocalMusic(store); e != nil {
		t.Fatal(e)
	}
	fetch := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", localArtPrefix+LocalTrackID(track.ID), nil)
		r.Header.Set(KeyHeader, auth.key)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	w := fetch()
	if w.Code != 200 || w.Body.String() != string(pic) {
		t.Fatalf("embedded art: %d %s", w.Code, w.Body.String())
	}
	if e = os.WriteFile(path, append(data, 1), 0600); e != nil {
		t.Fatal(e)
	}
	if w = fetch(); w.Code != 404 {
		t.Fatal("stale offsets accepted")
	}
}
