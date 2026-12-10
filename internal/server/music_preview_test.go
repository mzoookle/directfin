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
	lib.Store(&library.Index{Items: map[string]*library.Item{}})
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
	w := call("GET", "/rest/tokenInfo.view?f=json&apiKey="+url.QueryEscape(bk), "", "", nil, 200)
	if !strings.Contains(w.Body.String(), fmt.Sprintf(`"username":"%s"`, bob.Username)) {
		t.Fatal("incorrect token owner")
	}
	w = call("GET", "/rest/stream.view?f=json&apiKey="+url.QueryEscape(ak), "", "", nil, 200)
	if !strings.Contains(w.Body.String(), `"code":0`) {
		t.Fatal("preview exposed stream")
	}
	if e = svc.AdminMemberAction(ctx, admin, alice.ID, alice.Revision, "revoke", ""); e != nil {
		t.Fatal(e)
	}
	ping(url.Values{"u": {alice.Username}, "p": {ap}}, `"code":40`)
	ping(url.Values{"apiKey": {ak}}, `"code":44`)
	ping(url.Values{"apiKey": {bk}}, `"status":"ok"`)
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
