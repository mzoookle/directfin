package server

import (
	"context"
	"crypto/md5"
	"directfin/internal/config"
	"directfin/internal/identity"
	"directfin/internal/library"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMultiuserMusicPreviewBolt(t *testing.T) {
	testMultiuserMusicPreview(t, config.Config{DatabaseDriver: "bbolt", DataDir: t.TempDir()})
}
func TestMultiuserMusicPreviewPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to disposable database")
	}
	testMultiuserMusicPreview(t, config.Config{DatabaseDriver: "postgres", DatabaseURL: dsn})
}
func testMultiuserMusicPreview(t *testing.T, c config.Config) {
	t.Helper()
	const origin = "https://directfin.example.test"
	const password = "media-preview-password"
	c.Multiuser, c.Web, c.Jellyfin, c.Subsonic = true, true, true, true
	c.WebOrigin, c.TokenSecret, c.SubsonicEncryptionKey = origin, strings.Repeat("s", 64), strings.Repeat("ab", 32)
	c.WebAuth.LocalLogin = true
	if c.DatabaseDriver == "bbolt" {
		if e := os.Chmod(c.DataDir, 0700); e != nil {
			t.Fatal(e)
		}
	}
	db, e := openIdentity(c)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx := context.Background()
	svc := identity.NewService(db)
	create := func(role identity.Role) (identity.User, string) {
		t.Helper()
		u, e := identity.NewUser("preview", "Preview", role)
		if e != nil {
			t.Fatal(e)
		}
		u.Username += "-" + u.ID
		u.PasswordHash, e = identity.HashPassword(password)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		_, token, e := svc.Login(ctx, "web", u.Username, password)
		if e != nil {
			t.Fatal(e)
		}
		return u, token
	}
	alice, at := create(identity.RoleMember)
	bob, bt := create(identity.RoleMember)
	_, admin := create(identity.RoleAdmin)
	lib := &library.Store{}
	file := filepath.Join(t.TempDir(), "sample.mp3")
	if e := os.WriteFile(file, []byte("0123456789"), 0600); e != nil {
		t.Fatal(e)
	}
	cover := filepath.Join(t.TempDir(), "cover.jpg")
	if e := os.WriteFile(cover, []byte("cover"), 0600); e != nil {
		t.Fatal(e)
	}
	track := &library.Track{ID: "sample", Title: "Sample song", Path: file, Size: 10, AlbumID: "album", ArtistID: "artist", Artist: "Example artist", Album: "Example album"}
	album := &library.Album{ID: "album", ArtistID: "artist", Name: "Example album", Cover: cover, Tracks: []*library.Track{track}}
	artist := &library.Artist{ID: "artist", Name: "Example artist", Albums: []*library.Album{album}}
	lib.Store(&library.Index{Items: map[string]*library.Item{}, Music: &library.Music{Tracks: map[string]*library.Track{track.ID: track}, Albums: map[string]*library.Album{album.ID: album}, Artists: map[string]*library.Artist{artist.ID: artist}}})
	a, e := buildMultiuserAdapters(c, lib, svc)
	if e != nil {
		t.Fatal(e)
	}
	h := newMonitorWithAdapters(c, lib, a)
	call := func(method, path, token, csrf string, form url.Values, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-directfin-session", Value: token})
		}
		if csrf != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-directfin-csrf", Value: csrf})
		}
		if method == "POST" {
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d", method, strings.Split(path, "?")[0], w.Code, want)
		}
		return w
	}
	// Browser music needs only the browser session, before app credentials exist.
	for _, path := range []string{"/browse/music", "/browse/music?kind=artists", "/browse/music?kind=albums", "/browse/music?kind=tracks", "/browse/music?kind=album&id=album", "/browse/?q=Sample&scope=music"} {
		w := call("GET", path, at, "", nil, 200)
		if !strings.Contains(w.Body.String(), alice.Username) || strings.Contains(w.Body.String(), "?grant=") || strings.Contains(w.Body.String(), at) {
			t.Fatal("incorrect browser account or signed URL")
		}
	}
	w := call("GET", "/browse/music?kind=tracks", at, "", nil, 200)
	if !strings.Contains(w.Body.String(), "/browse/audio/sample") || !strings.Contains(w.Body.String(), "Sample song") {
		t.Fatal("missing playable track")
	}
	if w := call("GET", "/browse/music", "", "", nil, 303); w.Header().Get("Location") != "/browse/auth/login" {
		t.Fatal("wrong music login redirect")
	}
	for _, path := range []string{"/browse/audio/sample", "/browse/music-art/album", "/browse/music?kind=lyrics&id=sample"} {
		call("GET", path, "", "", nil, 401)
		call("POST", path, at, "", nil, 405)
		call("GET", path+map[bool]string{true: "&", false: "?"}[strings.Contains(path, "?")]+"grant=legacy", at, "", nil, 401)
		w := call("GET", path, at, "", nil, 200)
		if w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("browser music cache or CORS policy")
		}
	}
	for _, path := range []string{"/browse/cast", "/browse/cast-art/album", "/browse/sender.js"} {
		call("GET", path, at, "", nil, 404)
	}
	rangeReq := httptest.NewRequest("GET", origin+"/browse/audio/sample", nil)
	rangeReq.AddCookie(&http.Cookie{Name: "__Host-directfin-session", Value: at})
	rangeReq.Header.Set("Range", "bytes=2-4")
	partial := httptest.NewRecorder()
	h.ServeHTTP(partial, rangeReq)
	if partial.Code != 206 || partial.Body.String() != "234" || partial.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("browser audio range failed")
	}
	call("HEAD", "/browse/audio/sample", at, "", nil, 200)
	// Test the real remote provider with a controlled Invidious origin. No
	// client credentials or browser referrer may reach the upstream.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, header := range []string{"Authorization", "Cookie", "Referer", "X-Emby-Token"} {
			if r.Header.Get(header) != "" {
				t.Error("forwarded browser credential header")
			}
		}
		for _, key := range []string{"grant", "p", "apiKey", "api_key"} {
			if r.URL.Query().Has(key) {
				t.Error("forwarded credential query parameter")
			}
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
	remoteConfig := c
	remoteConfig.InvidiousOrigin, remoteConfig.RemoteMusicMode = upstream.URL, "combined"
	remoteAdapters, e := buildMultiuserAdapters(remoteConfig, lib, svc)
	if e != nil {
		t.Fatal(e)
	}
	remoteHandler := newMonitorWithAdapters(remoteConfig, lib, remoteAdapters)
	remoteReq := httptest.NewRequest("GET", origin+"/browse/audio/yt:abcdefghijk", nil)
	remoteReq.AddCookie(&http.Cookie{Name: "__Host-directfin-session", Value: at})
	remoteReq.Header.Set("Range", "bytes=2-4")
	remoteReq.Header.Set("Referer", origin+"/browse/music")
	remoteReq.Header.Set("Authorization", "Bearer not-for-upstream")
	remoteResult := httptest.NewRecorder()
	remoteHandler.ServeHTTP(remoteResult, remoteReq)
	if remoteResult.Code != 206 || remoteResult.Body.String() != "234" || remoteResult.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("browser remote audio range failed")
	}
	remoteReq = httptest.NewRequest("GET", origin+"/browse/audio/yt:abcdefghijk", nil)
	remoteResult = httptest.NewRecorder()
	remoteHandler.ServeHTTP(remoteResult, remoteReq)
	if remoteResult.Code != 401 {
		t.Fatal("unauthenticated remote audio accepted")
	}
	_, mediaToken, e := svc.Login(ctx, "jellyfin", alice.Username, password)
	if e != nil {
		t.Fatal(e)
	}
	call("GET", "/browse/audio/sample", mediaToken, "", nil, 401)
	generate := func(token, action string) string {
		t.Helper()
		w := call("GET", "/browse/auth/music", token, "", nil, 200)
		var csrf string
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == "__Host-directfin-csrf" {
				csrf = cookie.Value
			}
		}
		if csrf == "" {
			t.Fatal("missing CSRF")
		}
		w = call("POST", "/browse/auth/music", token, csrf, url.Values{"csrf": {csrf}, "action": {action}}, 200)
		m := regexp.MustCompile(`id="new-music-secret" value="([a-z0-9.]+)"`).FindStringSubmatch(w.Body.String())
		if len(m) != 2 {
			t.Fatal("missing generated secret")
		}
		return m[1]
	}
	ap, ak, bk := generate(at, "rotate-password"), generate(at, "rotate-key"), generate(bt, "rotate-key")
	call("GET", "/browse/audio/sample", ak, "", nil, 401)
	ping := func(q url.Values, part string) {
		t.Helper()
		q.Set("f", "json")
		w := call("GET", "/rest/ping.view?"+q.Encode(), "", "", nil, 200)
		if !strings.Contains(w.Body.String(), part) {
			t.Fatal("unexpected ping response")
		}
	}
	ping(url.Values{"u": {alice.Username}, "p": {ap}}, `"status":"ok"`)
	ping(url.Values{"u": {alice.Username}, "p": {"enc:" + hex.EncodeToString([]byte(ap))}}, `"status":"ok"`)
	salt := "preview-test-salt"
	digest := md5.Sum([]byte(ap + salt))
	ping(url.Values{"u": {alice.Username}, "s": {salt}, "t": {hex.EncodeToString(digest[:])}}, `"status":"ok"`)

	ping(url.Values{"apiKey": {ak}}, `"status":"ok"`)
	ping(url.Values{"u": {alice.Username}, "p": {password}}, `"code":40`)
	ping(url.Values{"apiKey": {ak}, "u": {alice.Username}}, `"code":43`)
	w = call("GET", "/rest/tokenInfo.view?f=json&apiKey="+url.QueryEscape(bk), "", "", nil, 200)
	if !strings.Contains(w.Body.String(), fmt.Sprintf(`"username":"%s"`, bob.Username)) {
		t.Fatal("incorrect token owner")
	}
	w = call("GET", "/rest/stream.view?id=sample&apiKey="+url.QueryEscape(ak), "", "", nil, 200)
	if w.Body.String() != "0123456789" {
		t.Fatal("authenticated stream failed")
	}
	w = call("GET", "/rest/search3?f=json&query=Sample&apiKey="+url.QueryEscape(bk), "", "", nil, 200)
	if !strings.Contains(w.Body.String(), "Sample song") {
		t.Fatal("authenticated search failed")
	}
	w = call("GET", "/rest/stream.view?f=json&id=sample", "", "", nil, 200)
	if !strings.Contains(w.Body.String(), `"code":40`) {
		t.Fatal("unauthenticated stream accepted")
	}
	if e = svc.AdminMemberAction(ctx, admin, alice.ID, alice.Revision, "revoke", ""); e != nil {
		t.Fatal(e)
	}
	ping(url.Values{"u": {alice.Username}, "p": {ap}}, `"code":40`)
	ping(url.Values{"apiKey": {ak}}, `"code":44`)
	ping(url.Values{"apiKey": {bk}}, `"status":"ok"`)
	call("GET", "/browse/audio/sample", at, "", nil, 401)
	call("GET", "/browse/music-art/album", at, "", nil, 401)
	call("GET", "/browse/music?kind=lyrics&id=sample", at, "", nil, 401)
	call("GET", "/browse/audio/sample", bt, "", nil, 200)
	w = call("GET", "/rest/stream.view?f=json&id=sample&apiKey="+url.QueryEscape(ak), "", "", nil, 200)
	if !strings.Contains(w.Body.String(), `"code":44`) {
		t.Fatal("revoked key can stream")
	}
	w = call("GET", "/rest/stream.view?id=sample&apiKey="+url.QueryEscape(bk), "", "", nil, 200)
	if w.Body.String() != "0123456789" {
		t.Fatal("other account affected")
	}
	if _, e = svc.Resolve(ctx, "web", at); e == nil {
		t.Fatal("admin failed to revoke web session")
	}
	if _, e = svc.Resolve(ctx, "web", bt); e != nil {
		t.Fatal("other account affected")
	}
	// Fresh web login must not restore deleted credentials.
	_, fresh, e := svc.Login(ctx, "web", alice.Username, password)
	if e != nil {
		t.Fatal(e)
	}
	w = call("GET", "/browse/auth/music", fresh, "", nil, 200)
	if strings.Contains(w.Body.String(), ap) || strings.Contains(w.Body.String(), ak) {
		t.Fatal("secret redisplayed")
	}
	// Disable and re-enable must not resurrect either kind of credential.
	ap, ak = generate(fresh, "rotate-password"), generate(fresh, "rotate-key")
	current, e := db.ByID(ctx, alice.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.AdminMemberAction(ctx, admin, alice.ID, current.Revision, "disable", ""); e != nil {
		t.Fatal(e)
	}
	ping(url.Values{"u": {alice.Username}, "p": {ap}}, `"code":40`)
	ping(url.Values{"apiKey": {ak}}, `"code":44`)
	current, e = db.ByID(ctx, alice.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.AdminMemberAction(ctx, admin, alice.ID, current.Revision, "enable", ""); e != nil {
		t.Fatal(e)
	}
	ping(url.Values{"u": {alice.Username}, "p": {ap}}, `"code":40`)
	ping(url.Values{"apiKey": {ak}}, `"code":44`)
	_, fresh, e = svc.Login(ctx, "web", alice.Username, password)
	if e != nil {
		t.Fatal(e)
	}
	ap, ak = generate(fresh, "rotate-password"), generate(fresh, "rotate-key")
	current, e = db.ByID(ctx, alice.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.AdminMemberAction(ctx, admin, alice.ID, current.Revision, "reset", "replacement-preview-password"); e != nil {
		t.Fatal(e)
	}
	ping(url.Values{"u": {alice.Username}, "p": {ap}}, `"code":40`)
	ping(url.Values{"apiKey": {ak}}, `"code":44`)
	ping(url.Values{"apiKey": {bk}}, `"status":"ok"`)
}
