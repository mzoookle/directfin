package subsonic

import (
	"context"
	"directfin/internal/identity"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMusicDispatchRequest(t *testing.T) {
	r := httptest.NewRequest("POST", "/rest/stream?apiKey=secret", strings.NewReader("p=secret"))
	r.Header.Set("Authorization", "secret")
	r.Header.Set("Cookie", "secret")
	r.Header.Set("Referer", "https://example.test/?secret")
	r.Header.Set("Range", "bytes=1-2")
	q := url.Values{"u": {"alice"}, "p": {"secret"}, "apiKey": {"secret"}, "t": {"secret"}, "s": {"secret"}, "id": {"track"}}
	clean, params := musicDispatchRequest(r, q)
	if len(params) != 1 || params.Get("id") != "track" || clean.URL.RawQuery != "" || clean.RequestURI != "/rest/stream" || clean.Header.Get("Authorization") != "" || clean.Header.Get("Cookie") != "" || clean.Header.Get("Referer") != "" || clean.Header.Get("Range") != "bytes=1-2" || clean.Body != http.NoBody || clean.Context() != r.Context() {
		t.Fatal("unsafe dispatch request")
	}
	if q.Get("apiKey") != "secret" || r.Header.Get("Authorization") != "secret" {
		t.Fatal("original request mutated")
	}
	for _, cmd := range []string{"createPlaylist", "deletePlaylist", "updateUser", "getUsers", "star", "setRating", "startScan", "getUser", "tokenInfo", "getOpenSubsonicExtensions"} {
		if readOnlyMusicCommand(cmd) {
			t.Fatal("unexpected command allowed", cmd)
		}
	}
	for _, explicit := range []bool{true, false} {
		w := httptest.NewRecorder()
		wrapped := privateMusicWriter{w}
		wrapped.Header().Set("Cache-Control", "private, max-age=300")
		if explicit {
			wrapped.WriteHeader(206)
		}
		_, _ = wrapped.Write([]byte("data"))
		if w.Result().Header.Get("Cache-Control") != "private, no-store" {
			t.Fatal("cache policy lost")
		}
	}
}

func TestMultiuserMusicCommands(t *testing.T) {
	const remoteID = "abcdefghijk"
	var upstreamCalls atomic.Int32
	slots := make(chan struct{}, 16)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if len(slots) != 0 {
			t.Error("authentication slot held during upstream request")
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" || strings.Contains(r.URL.RawQuery, "valid-key") || strings.Contains(r.URL.RawQuery, "valid-password") {
			t.Error("credential forwarded to upstream")
		}
		switch r.URL.Path {
		case "/api/v1/search":
			fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghijk","title":"Remote tune","author":"Remote artist","lengthSeconds":120}]`)
		case "/api/v1/videos/" + remoteID:
			fmt.Fprintf(w, `{"videoId":"%s","title":"Remote tune","author":"Remote artist","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/companion/videoplayback?sig=test","bitrate":"128000"}]}`, remoteID)
		case "/companion/videoplayback":
			if r.Header.Get("Range") != "bytes=4-7" {
				t.Error("missing range")
			}
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Content-Range", "bytes 4-7/10")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			fmt.Fprint(w, "abcd")
		default:
			t.Error("unexpected upstream request", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "track.mp3")
	cover := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(file, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cover, []byte("cover"), 0600); err != nil {
		t.Fatal(err)
	}
	track := &library.Track{ID: "local", Title: "Local tune", Artist: "Local artist", Album: "Local album", ArtistID: "artist", AlbumID: "album", Path: file, Cover: cover, Size: 10}
	album := &library.Album{ID: "album", Name: "Local album", Artist: "Local artist", ArtistID: "artist", Tracks: []*library.Track{track}, Cover: cover}
	artist := &library.Artist{ID: "artist", Name: "Local artist", Albums: []*library.Album{album}}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{"local": track}, Albums: map[string]*library.Album{"album": album}, Artists: map[string]*library.Artist{"artist": artist}}})
	var disabled atomic.Bool
	var policy atomic.Uint32
	policy.Store(uint32(identity.LibraryAll))
	a := &multiuserAuthPreview{access: func(context.Context, identity.Principal) (identity.LibraryPermissions, error) {
		return identity.LibraryPermissions(policy.Load()), nil
	}, slots: slots, library: &Adapter{Store: store, Remote: NewRemoteMusic(upstream.URL, "combined")}, credentials: previewAuthFunc(func(_ context.Context, q url.Values) (identity.Principal, error) {
		if disabled.Load() {
			return identity.Principal{}, identity.ErrUnauthorized
		}
		if q.Get("apiKey") == "valid-key" || (q.Get("u") == "alice" && q.Get("p") == "valid-password") {
			return identity.Principal{ID: "alice-id", Username: "alice"}, nil
		}
		return identity.Principal{}, identity.ErrUnauthorized
	})}
	a.SetScanStatus(func() (bool, int64) { return true, 123 })
	call := func(path, rangeHeader string, want int, part string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "not-an-upstream-credential")
		r.Header.Set("Cookie", "private=secret")
		r.Header.Set("Range", rangeHeader)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Body.String(), part) {
			t.Fatalf("%s: unexpected status/body %d %q", strings.Split(path, "?")[0], w.Code, w.Body.String())
		}
		return w
	}
	call("/rest/getOpenSubsonicExtensions?f=json", "", 200, `"songLyrics"`)
	call("/rest/getOpenSubsonicExtensions", "", 200, `name="apiKeyAuthentication"`)
	for _, cmd := range []string{"getArtists", "search3&query=tune", "stream&id=local", "stream&id=yt:" + remoteID, "getCoverArt&id=local"} {
		parts := strings.SplitN(cmd, "&", 2)
		path := "/rest/" + parts[0] + "?f=json"
		if len(parts) == 2 {
			path += "&" + parts[1]
		}
		call(path, "", 200, `"code":40`)
	}
	if upstreamCalls.Load() != 0 {
		t.Fatal("unauthenticated upstream access")
	}
	call("/rest/getArtists?f=json&apiKey=valid-key", "", 200, "Local artist")
	call("/rest/getScanStatus?f=json&apiKey=valid-key", "", 200, `"scanning":true`)
	call("/rest/getUser?f=json&username=alice&apiKey=valid-key", "", 200, `"streamRole":true`)
	call("/rest/getUser?f=json&username=bob&apiKey=valid-key", "", 200, `"code":50`)
	w := call("/rest/stream?id=local&u=alice&p=valid-password", "bytes=2-4", 206, "234")
	if w.Result().Header.Get("Content-Range") != "bytes 2-4/10" {
		t.Fatal("local seek failed")
	}
	w = call("/rest/getCoverArt?id=local&apiKey=valid-key", "", 200, "cover")
	if w.Result().Header.Get("Cache-Control") != "private, no-store" {
		t.Fatal("art cache policy")
	}
	call("/rest/search3?f=json&query=tune&apiKey=valid-key", "", 200, "Remote tune")
	w = call("/rest/stream?id=yt:"+remoteID+"&apiKey=valid-key", "bytes=4-7", 206, "abcd")
	if w.Result().Header.Get("Content-Range") != "bytes 4-7/10" {
		t.Fatal("remote seek failed")
	}
	call("/rest/download?f=json&id=yt:"+remoteID+"&apiKey=valid-key", "", 200, `"code":70`)
	call("/rest/createPlaylist?f=json&apiKey=valid-key", "", 200, `"code":0`)
	policy.Store(uint32(identity.LibraryLocalMusic))
	beforeLocal := upstreamCalls.Load()
	w = call("/rest/search3?f=json&query=tune&apiKey=valid-key", "", 200, "Local tune")
	if strings.Contains(w.Body.String(), "Remote tune") {
		t.Fatal("remote search leaked")
	}
	for _, cmd := range []string{"stream", "getSong", "getLyricsBySongId"} {
		call("/rest/"+cmd+"?f=json&id=yt:"+remoteID+"&apiKey=valid-key", "", 200, `"code":70`)
	}
	call("/rest/getCoverArt?id=yt:"+remoteID+"&apiKey=valid-key", "", 404, "")
	call("/rest/getSimilarSongs2?f=json&id=yt:"+remoteID+"&apiKey=valid-key", "", 200, `"song":[]`)
	if upstreamCalls.Load() != beforeLocal {
		t.Fatal("local-only account reached upstream")
	}
	policy.Store(uint32(identity.LibraryRemoteMusic))
	for _, cmd := range []string{"stream", "download", "getSong", "getLyricsBySongId"} {
		call("/rest/"+cmd+"?f=json&id=local&apiKey=valid-key", "", 200, `"code":70`)
	}
	call("/rest/getCoverArt?id=local&apiKey=valid-key", "", 404, "")
	w = call("/rest/search3?f=json&query=tune&apiKey=valid-key", "", 200, "Remote tune")
	if strings.Contains(w.Body.String(), "Local tune") || strings.Contains(w.Body.String(), "Local album") {
		t.Fatal("local search leaked")
	}
	call("/rest/getUser?f=json&username=alice&apiKey=valid-key", "", 200, `"downloadRole":false`)
	policy.Store(0)
	beforeNone := upstreamCalls.Load()
	call("/rest/getMusicFolders?f=json&apiKey=valid-key", "", 200, `"musicFolder":[]`)
	call("/rest/getScanStatus?f=json&apiKey=valid-key", "", 200, `"count":0`)
	call("/rest/stream?f=json&id=local&apiKey=valid-key", "", 200, `"code":70`)
	call("/rest/stream?f=json&id=yt:"+remoteID+"&apiKey=valid-key", "", 200, `"code":70`)
	if upstreamCalls.Load() != beforeNone {
		t.Fatal("no-access account reached upstream")
	}
	policy.Store(16)
	call("/rest/search3?f=json&query=tune&apiKey=valid-key", "", 503, "Authorization unavailable")
	disabled.Store(true)
	before := upstreamCalls.Load()
	call("/rest/stream?f=json&id=yt:"+remoteID+"&apiKey=valid-key", "", 200, `"code":40`)
	if upstreamCalls.Load() != before {
		t.Fatal("revoked credential reached provider")
	}
}
