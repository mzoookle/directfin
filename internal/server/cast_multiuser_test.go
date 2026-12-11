package server

import (
	"context"
	"directfin/internal/config"
	"directfin/internal/identity"
	"directfin/internal/library"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMultiuserCastHTTPBolt(t *testing.T) {
	testMultiuserCastHTTP(t, config.Config{DatabaseDriver: "bbolt", DataDir: t.TempDir()})
}
func TestMultiuserCastHTTPPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	testMultiuserCastHTTP(t, config.Config{DatabaseDriver: "postgres", DatabaseURL: dsn})
}
func testMultiuserCastHTTP(t *testing.T, c config.Config) {
	t.Helper()
	const origin = "https://directfin.example.test"
	const castOrigin = "https://receiver.example.test"
	const password = "cast-test-password"
	c.Multiuser, c.Jellyfin, c.Web, c.Subsonic, c.Cast = true, true, true, true, true
	c.WebOrigin, c.CastBase, c.TokenSecret, c.SubsonicEncryptionKey = origin, castOrigin, strings.Repeat("s", 64), strings.Repeat("ab", 32)
	c.WebAuth.LocalLogin = true
	var upstreamCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		for _, key := range []string{"Authorization", "Cookie", "Referer", "X-Emby-Token"} {
			if r.Header.Get(key) != "" {
				t.Error("receiver credentials reached upstream")
			}
		}
		if r.URL.Query().Has("grant") {
			t.Error("receiver grant reached upstream")
		}
		switch r.URL.Path {
		case "/api/v1/videos/abcdefghijk":
			fmt.Fprint(w, `{"videoId":"abcdefghijk","title":"Remote song","author":"Artist","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/companion/videoplayback?sig=test","bitrate":"128000"}]}`)
		case "/companion/videoplayback":
			if r.Header.Get("Range") != "bytes=2-4" {
				t.Error("missing remote range")
			}
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Content-Range", "bytes 2-4/10")
			w.Header().Set("Content-Length", "3")
			w.WriteHeader(206)
			fmt.Fprint(w, "234")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	c.InvidiousOrigin, c.RemoteMusicMode = upstream.URL, "combined"
	if c.DatabaseDriver == "bbolt" {
		if err := os.Chmod(c.DataDir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	db, err := openIdentity(c)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	svc := identity.NewService(db)
	create := func(role identity.Role) (identity.User, string) {
		t.Helper()
		u, err := identity.NewUser("cast-test", "Cast test", role)
		if err != nil {
			t.Fatal(err)
		}
		u.Username += "-" + u.ID
		u.PasswordHash, err = identity.HashPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		_, token, err := svc.Login(ctx, "web", u.Username, password)
		if err != nil {
			t.Fatal(err)
		}
		return u, token
	}
	member, token := create(identity.RoleMember)
	_, admin := create(identity.RoleAdmin)
	_, other := create(identity.RoleMember)
	write := func(name, content string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	file, episodeFile, audio, cover := write("movie.mp4", "0123456789"), write("episode.mp4", "0123456789"), write("audio.mp3", "0123456789"), write("cover.jpg", "cover")
	movie, episode, trackID, albumID := library.ID("cast-movie"), library.ID("cast-episode"), library.ID("cast-track"), library.ID("cast-album")
	track := &library.Track{ID: trackID, Title: "Local song", AlbumID: albumID, Path: audio, Artist: "Artist", Album: "Album"}
	lib := &library.Store{}
	lib.Store(&library.Index{Items: map[string]*library.Item{movie: {ID: movie, Type: "Movie", Name: "Movie", Files: []string{file}}, episode: {ID: episode, Type: "Episode", Name: "Episode", Files: []string{episodeFile}}}, Music: &library.Music{Tracks: map[string]*library.Track{trackID: track}, Albums: map[string]*library.Album{albumID: {ID: albumID, Name: "Album", Cover: cover, Tracks: []*library.Track{track}}}}})
	adapters, err := buildMultiuserAdapters(c, lib, svc)
	if err != nil {
		t.Fatal(err)
	}
	h := newMonitorWithAdapters(c, lib, adapters)
	call := func(method, path, tok, byteRange string, want int) *httptest.ResponseRecorder {
		t.Helper()
		if strings.HasPrefix(path, "/") {
			path = origin + path
		}
		r := httptest.NewRequest(method, path, nil)
		if tok != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-directfin-session", Value: tok})
		}
		if byteRange != "" {
			r.Header.Set("Range", byteRange)
		}
		r.Header.Set("Origin", "https://receiver.example.test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, strings.Split(path, "?")[0], w.Code, want)
		}
		return w
	}
	controller := func(q, tok string) (string, string) {
		t.Helper()
		w := call("GET", "/browse/cast?"+q, tok, "", 200)
		body := w.Body.String()
		if strings.Contains(body, tok) {
			t.Fatal("raw browser session exposed")
		}
		extract := func(attr string) string {
			m := regexp.MustCompile(attr + `="([^"]+)"`).FindStringSubmatch(body)
			if len(m) != 2 {
				return ""
			}
			return html.UnescapeString(m[1])
		}
		media, art := extract("data-url"), extract("data-art")
		if !strings.HasPrefix(media, castOrigin+"/browse/cast-receiver/") || !strings.Contains(media, "grant=dfcast1.") {
			t.Fatal("missing scoped Cast URL")
		}
		return media, art
	}
	movieQ := url.Values{"item": {movie}, "source": {library.ID(file)}}.Encode()
	episodeQ := url.Values{"item": {episode}, "source": {library.ID(episodeFile)}}.Encode()
	trackQ := url.Values{"track": {trackID}}.Encode()
	remoteQ := url.Values{"track": {"yt:abcdefghijk"}}.Encode()
	call("GET", "/browse/cast?"+movieQ, "", "", 303)
	call("GET", "/browse/cast?"+movieQ+"&item="+movie, token, "", 400)
	movieURL, _ := controller(movieQ, token)
	episodeURL, _ := controller(episodeQ, token)
	audioURL, artURL := controller(trackQ, token)
	remoteURL, remoteArt := controller(remoteQ, token)
	if artURL == "" || remoteArt == "" {
		t.Fatal("missing artwork grants")
	}
	for _, link := range []string{movieURL, episodeURL, audioURL, remoteURL} {
		w := call("GET", link, "", "bytes=2-4", 206)
		if w.Body.String() != "234" || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Cross-Origin-Resource-Policy") != "cross-origin" {
			t.Fatal("invalid receiver range or headers")
		}
		call("OPTIONS", link, "", "", 204)
		call("POST", link, "", "", 405)
	}
	call("HEAD", movieURL, "", "", 200)
	call("GET", artURL, "", "", 200)
	call("GET", strings.Split(movieURL, "?")[0], token, "", 401)
	call("GET", movieURL+"&grant=duplicate", "", "", 401)
	call("GET", strings.Replace(movieURL, "/movie/", "/episode/", 1), "", "", 401)
	call("GET", strings.Replace(audioURL, "/local-audio/", "/local-artwork/", 1), "", "", 401)
	call("GET", movieURL+"0", "", "", 401)
	parsed, _ := url.Parse(movieURL)
	call("GET", "/browse/media/"+movie+"/"+library.ID(file)+"?"+parsed.RawQuery, token, "", 401)
	w := call("GET", "/browse/media/"+movie+"/"+library.ID(file), token, "bytes=2-4", 206)
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("ordinary media has receiver CORS")
	}
	otherURL, _ := controller(movieQ, other)
	if err := svc.AdminMemberAction(ctx, admin, member.ID, member.Revision, identity.LibraryPermissionAction(identity.LibraryMovies), ""); err != nil {
		t.Fatal(err)
	}
	before := upstreamCalls.Load()
	for _, link := range []string{movieURL, episodeURL, audioURL, artURL, remoteURL, remoteArt} {
		call("GET", link, "", "", 401)
	}
	if upstreamCalls.Load() != before {
		t.Fatal("revoked grant reached upstream")
	}
	_, fresh, err := svc.Login(ctx, "web", member.Username, password)
	if err != nil {
		t.Fatal(err)
	}
	call("GET", "/browse/cast?"+episodeQ, fresh, "", 404)
	call("GET", "/browse/cast?"+trackQ, fresh, "", 404)
	call("GET", "/browse/cast?"+remoteQ, fresh, "", 404)
	freshURL, _ := controller(movieQ, fresh)
	call("GET", freshURL, "", "bytes=2-4", 206)
	call("GET", otherURL, "", "bytes=2-4", 206)
	if err := svc.Logout(ctx, "web", fresh); err != nil {
		t.Fatal(err)
	}
	call("GET", freshURL, "", "", 401)
	c.Cast = false
	disabled, err := buildMultiuserAdapters(c, lib, svc)
	if err != nil {
		t.Fatal(err)
	}
	h = newMonitorWithAdapters(c, lib, disabled)
	call("GET", otherURL, "", "", 404)
	call("GET", "/browse/cast?"+movieQ, other, "", 404)
}
