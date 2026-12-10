package server

import (
	"context"
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/identity"
	"directfin/internal/library"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMultiuserWebBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	testMultiuserWeb(t, config.Config{DatabaseDriver: "bbolt", DataDir: dir})
}
func TestMultiuserWebPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	testMultiuserWeb(t, config.Config{DatabaseDriver: "postgres", DatabaseURL: dsn})
}
func testMultiuserWeb(t *testing.T, c config.Config) {
	t.Helper()
	const origin = "https://directfin.example.test"
	const password = "test-web-media-password"
	c.Multiuser, c.Web, c.Jellyfin, c.Emby = true, true, true, true
	c.WebOrigin, c.ServerID, c.TokenSecret = origin, "web-test", strings.Repeat("s", 64)
	c.WebAuth.LocalLogin = true
	db, err := openIdentity(c)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = db.Close()
		}
	}()
	ctx := context.Background()
	create := func(prefix string) identity.User {
		t.Helper()
		u, e := identity.NewUser(prefix, prefix, identity.RoleMember)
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
		return u
	}
	alice, bob := create("alice"), create("bob")
	file := filepath.Join(t.TempDir(), "sample.mp4")
	if err = os.WriteFile(file, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	id, source := library.ID("sample"), library.ID(file)
	item := &library.Item{ID: id, Name: "Sample movie", Type: "Movie", Files: []string{file}, Primary: file}
	lib := &library.Store{}
	lib.Store(&library.Index{Items: map[string]*library.Item{id: item}})
	svc := identity.NewService(db)
	a, err := buildMultiuserAdapters(c, lib, svc)
	if err != nil {
		t.Fatal(err)
	}
	h := newMonitorWithAdapters(c, lib, a)
	call := func(method, path string, form url.Values, cookies []*http.Cookie, headers map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", origin)
		}
		for _, v := range cookies {
			r.AddCookie(v)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, strings.Split(path, "?")[0], w.Code, want)
		}
		return w
	}
	getCookie := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == name && cookie.MaxAge > 0 {
				return cookie
			}
		}
		t.Fatal("missing cookie", name)
		return nil
	}
	login := func(u identity.User) *http.Cookie {
		t.Helper()
		w := call("GET", "/browse/auth/login", nil, nil, nil, 200)
		csrf := getCookie(w, "__Host-directfin-csrf")
		if !strings.Contains(w.Body.String(), "/browse/auth/style.css") {
			t.Fatal("missing branded login")
		}
		w = call("POST", "/browse/auth/login", url.Values{"username": {u.Username}, "password": {password}, "csrf": {csrf.Value}}, []*http.Cookie{csrf}, nil, 303)
		if w.Header().Get("Location") != "/browse/" {
			t.Fatal("login did not redirect to library")
		}
		s := getCookie(w, "__Host-directfin-session")
		if !s.Secure || !s.HttpOnly || s.Path != "/" || s.Domain != "" {
			t.Fatal("unsafe session cookie")
		}
		return s
	}
	media := "/browse/media/" + id + "/" + source
	art := "/browse/art/" + id
	if w := call("GET", "/browse/", nil, nil, nil, 303); w.Header().Get("Location") != "/browse/auth/login" {
		t.Fatal("wrong login redirect")
	}
	for _, path := range []string{media, art} {
		call("GET", path, nil, nil, nil, 401)
	}
	for _, path := range []string{"/browse/style.css", "/browse/logo.svg", "/browse/auth/style.css"} {
		call("GET", path, nil, nil, nil, 200)
	}
	for _, path := range []string{"/browse/cast", "/browse/music", "/browse/sender.js", "/browse/audio/x", "/browse/cast-art/x", "/rest/ping.view", "/plex/library/sections", "/dlna/desc.xml"} {
		call("GET", path, nil, nil, nil, 404)
	}
	_, mediaToken, err := svc.Login(ctx, "jellyfin", alice.Username, password)
	if err != nil {
		t.Fatal(err)
	}
	call("GET", media, nil, nil, map[string]string{"Authorization": "Bearer " + mediaToken}, 401)
	call("GET", media, nil, []*http.Cookie{{Name: "__Host-directfin-session", Value: mediaToken}}, nil, 401)
	old := auth.New("shared", password, c.TokenSecret, library.ID(c.ServerID))
	grant := old.StreamGrantFor("web", id, source, time.Now().Add(time.Hour))
	call("GET", media+"?grant="+url.QueryEscape(grant), nil, nil, nil, 401)
	ac, bc := login(alice), login(bob)
	for _, v := range []struct {
		u identity.User
		s *http.Cookie
	}{{alice, ac}, {bob, bc}} {
		cookies := []*http.Cookie{v.s}
		w := call("GET", "/browse/?q=Sample", nil, cookies, nil, 200)
		if !strings.Contains(w.Body.String(), v.u.Username) || !strings.Contains(w.Body.String(), media) || strings.Contains(w.Body.String(), "?grant=") || strings.Contains(w.Body.String(), v.s.Value) {
			t.Fatal("incorrect user or playback URL")
		}
		call("GET", art, nil, cookies, nil, 200)
		w = call("GET", media, nil, cookies, map[string]string{"Range": "bytes=2-4"}, 206)
		if w.Body.String() != "234" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("range or CORS failure")
		}
		call("HEAD", media, nil, cookies, nil, 200)
		call("POST", media, nil, cookies, nil, 405)
		call("GET", media+"?grant="+url.QueryEscape(grant), nil, cookies, nil, 401)
		call("GET", "/Users/Me", nil, nil, map[string]string{"X-Emby-Token": v.s.Value}, 401)
	}
	w := call("GET", "/browse/auth/session", nil, []*http.Cookie{ac}, nil, 200)
	if !strings.Contains(w.Body.String(), "API connection center") || !strings.Contains(w.Body.String(), alice.Username) || !strings.Contains(w.Body.String(), origin+"/jellyfin") || !strings.Contains(w.Body.String(), origin+"/emby") || strings.Contains(w.Body.String(), bob.Username) || strings.Contains(w.Body.String(), password) {
		t.Fatal("incorrect account profile")
	}
	csrf := getCookie(w, "__Host-directfin-csrf")
	call("POST", "/browse/auth/logout", url.Values{"csrf": {csrf.Value}}, []*http.Cookie{ac, csrf}, nil, 303)
	call("GET", media, nil, []*http.Cookie{ac}, nil, 401)
	call("GET", media, nil, []*http.Cookie{bc}, nil, 200)
	call("GET", "/Users/Me", nil, nil, map[string]string{"X-Emby-Token": mediaToken}, 200)
	bob.Disabled = true
	if _, err = db.Update(ctx, bob); err != nil {
		t.Fatal(err)
	}
	call("GET", art, nil, []*http.Cookie{bc}, nil, 401)
	ac = login(alice)
	w = call("GET", "/browse/auth/session", nil, []*http.Cookie{ac}, nil, 200)
	csrf = getCookie(w, "__Host-directfin-csrf")
	const replacement = "replacement-test-media-password"
	call("POST", "/browse/auth/password", url.Values{"csrf": {csrf.Value}, "current": {password}, "password": {replacement}, "confirm": {replacement}}, []*http.Cookie{ac, csrf}, nil, 303)
	call("GET", media, nil, []*http.Cookie{ac}, nil, 401)
	call("GET", "/Users/Me", nil, nil, map[string]string{"X-Emby-Token": mediaToken}, 401)
	_, freshToken, err := svc.Login(ctx, "web", alice.Username, replacement)
	if err != nil {
		t.Fatal(err)
	}
	ac = &http.Cookie{Name: "__Host-directfin-session", Value: freshToken}
	call("GET", media, nil, []*http.Cookie{ac}, nil, 200)
	call("GET", "/browse/auth/admin", nil, []*http.Cookie{ac}, nil, 403)
	admin := create("admin")
	admin.Role = identity.RoleAdmin
	admin, err = db.Update(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	ad := login(admin)
	w = call("GET", "/browse/auth/session", nil, []*http.Cookie{ad}, nil, 200)
	if !strings.Contains(w.Body.String(), "/browse/auth/admin") {
		t.Fatal("missing admin link")
	}
	w = call("GET", "/browse/auth/admin", nil, []*http.Cookie{ad}, nil, 200)
	if strings.Contains(w.Body.String(), ad.Value) || strings.Contains(w.Body.String(), bob.PasswordHash) {
		t.Fatal("directory leaked credential")
	}
	csrf = getCookie(w, "__Host-directfin-csrf")
	bob, err = db.ByID(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"csrf": {csrf.Value}, "id": {bob.ID}, "revision": {adminRevision(bob.Revision)}, "action": {"enable"}}
	call("POST", "/browse/auth/admin/action", form, []*http.Cookie{ad, csrf}, nil, 303)
	bob, err = db.ByID(ctx, bob.ID)
	if err != nil || bob.Disabled {
		t.Fatal("admin failed to enable member", err)
	}
	bc = login(bob)
	form.Set("revision", adminRevision(bob.Revision))
	form.Set("action", "revoke")
	call("POST", "/browse/auth/admin/action", form, []*http.Cookie{ad, csrf}, nil, 303)
	call("GET", media, nil, []*http.Cookie{bc}, nil, 401)
	call("GET", media, nil, []*http.Cookie{ac}, nil, 200)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	call("GET", media, nil, []*http.Cookie{ac}, nil, 503)
}
