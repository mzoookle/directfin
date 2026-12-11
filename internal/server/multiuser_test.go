package server

import (
	"context"
	"directfin/internal/config"
	"directfin/internal/identity"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMultiuserStartupBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := config.Config{Multiuser: true, DatabaseDriver: "bbolt", DataDir: dir}
	multiuserStartupContract(t, c)
}

func TestMultiuserStartupPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	multiuserStartupContract(t, config.Config{Multiuser: true, DatabaseDriver: "postgres", DatabaseURL: dsn})
}

func multiuserStartupContract(t *testing.T, c config.Config) {
	t.Helper()
	c.Jellyfin = true
	c.Emby = true
	c.ServerID = "multiuser-test"
	c.TokenSecret = strings.Repeat("s", 64)
	c.Username = "media"
	c.Password = "legacy-test-password"
	db, err := openIdentity(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	ctx := context.Background()
	u, err := identity.NewUser("test", "Test", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	name := "test-" + u.ID
	if err = applyUserCommand(ctx, db, []string{"create", name, "member"}, strings.NewReader("test-client-password\n")); err != nil {
		t.Fatal(err)
	}
	if err = applyUserCommand(ctx, db, []string{"create", name, "admin"}, strings.NewReader("test-client-password\n")); err == nil {
		t.Fatal("duplicate account accepted")
	}
	u, err = db.ByUsername(ctx, name)
	if err != nil || u.Role != identity.RoleMember {
		t.Fatal("account creation failed")
	}
	issuer, subject := "https://idp.example.test/realms/directfin", "subject-"+u.ID
	if err = applyUserCommand(ctx, db, []string{"link-oidc", name, issuer, subject}, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	linked, err := db.(identity.OIDCStore).ByOIDC(ctx, identity.OIDCKey{Issuer: issuer, Subject: subject})
	if err != nil || linked.ID != u.ID || linked.PasswordHash != u.PasswordHash || linked.Revision != u.Revision {
		t.Fatal("link changed existing account")
	}
	if err = applyUserCommand(ctx, db, []string{"link-oidc", name, issuer, subject + "-other"}, strings.NewReader("")); err == nil {
		t.Fatal("relink accepted")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = openIdentity(c)
	if err != nil {
		t.Fatal(err)
	}
	lib := &library.Store{}
	lib.Store(&library.Index{Items: map[string]*library.Item{}})
	a, err := buildMultiuserAdapters(c, lib, identity.NewService(db))
	if err != nil {
		t.Fatal(err)
	}
	m := newMonitorWithAdapters(c, lib, a)
	call := func(h http.Handler, method, path, token, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, want)
		}
		return w
	}
	body, _ := json.Marshal(map[string]string{"Username": name, "Pw": "test-client-password"})
	login := func(h http.Handler, path string) string {
		t.Helper()
		w := call(h, "POST", path, "", string(body), 200)
		var v struct {
			AccessToken string
			User        struct{ ID string }
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.User.ID != u.ID || v.AccessToken == "" {
			t.Fatal("wrong identity")
		}
		return v.AccessToken
	}
	jt := login(m, "/Users/AuthenticateByName")
	em := protocolListener(m, "emby")
	et := login(em, "/Users/AuthenticateByName")
	call(m, "GET", "/jellyfin/Users/Me", jt, "", 200)
	call(m, "GET", "/emby/Users/Me", et, "", 200)
	call(em, "GET", "/Users/Me", jt, "", 401)
	call(m, "GET", "/Users/Me", et, "", 401)
	call(m, "POST", "/Users/AuthenticateByName", "", `{"Username":"media","Pw":"legacy-test-password"}`, 401)
	for _, path := range []string{"/browse/", "/rest/ping.view", "/plex/library/sections", "/dlna/desc.xml"} {
		call(m, "GET", path, jt, "", 404)
	}
	call(newMonitor(c, lib), "GET", "/Users/Me", jt, "", 404)
	if err = applyUserCommand(ctx, db, []string{"passwd", name}, strings.NewReader("replacement-client-password")); err != nil {
		t.Fatal(err)
	}
	call(m, "GET", "/Users/Me", jt, "", 401)
	if err = applyUserCommand(ctx, db, []string{"disable", name}, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	if err = applyUserCommand(ctx, db, []string{"enable", name}, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	c.Web = true
	if _, err = buildMultiuserAdapters(c, lib, identity.NewService(db)); err == nil {
		t.Fatal("unsafe configuration accepted")
	}
}
