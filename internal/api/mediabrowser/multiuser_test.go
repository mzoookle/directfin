package mediabrowser

import (
	"context"
	"directfin/internal/auth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMultiuserBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := identity.OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	multiuserContract(t, db)
}

func TestMultiuserPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	db, err := identity.OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal("could not open test database")
	}
	multiuserContract(t, db)
}

func multiuserContract(t *testing.T, db identity.Store) {
	t.Helper()
	closed := false
	defer func() {
		if !closed {
			_ = db.Close()
		}
	}()
	ctx := context.Background()
	const password = "a test media password"
	makeUser := func(name string) identity.User {
		t.Helper()
		u, err := identity.NewUser(name, name, identity.RoleMember)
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
		return u
	}
	alice, bob := makeUser("alice"), makeUser("bob")
	path := filepath.Join(t.TempDir(), "sample.mp4")
	if err := os.WriteFile(path, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	id, source := library.ID("sample"), library.ID(path)
	lib := &library.Store{}
	lib.Store(&library.Index{Items: map[string]*library.Item{id: {ID: id, Name: "Sample", Type: "Movie", Files: []string{path}, Primary: path}}})
	legacy := auth.New("shared", "old shared password", "old secret for testing only", library.ID("server"))
	base := &Adapter{Store: lib, Credentials: legacy, PublicUser: true, PublicArtwork: true, SignedSourceIDs: true}
	svc := identity.NewService(db)
	jf, err := NewMultiuserAdapter(base, svc)
	if err != nil {
		t.Fatal(err)
	}
	em, err := NewMultiuserAdapter(&Adapter{Store: lib, Credentials: legacy, ProductName: "Emby Server", PublicUser: true, PublicArtwork: true}, svc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewMultiuserAdapter(base, nil); err == nil {
		t.Fatal("nil identity service accepted")
	}
	call := func(h http.Handler, method, path, token, body string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: status %d, want %d", method, strings.Split(path, "?")[0], w.Code, code)
		}
		return w
	}
	login := func(h http.Handler, u identity.User) (string, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"Username": u.Username, "Pw": password})
		w := call(h, "POST", "/Users/AuthenticateByName", "", string(body), 200)
		var result struct {
			AccessToken string
			User        struct{ ID, Name string }
			SessionInfo struct{ ID, UserID string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.User.ID != u.ID || result.User.Name != u.Username || result.SessionInfo.UserID != u.ID || result.SessionInfo.ID == "" || result.AccessToken == "" {
			t.Fatal("incorrect login identity")
		}
		if strings.Contains(w.Body.String(), password) || strings.Contains(w.Body.String(), u.PasswordHash) {
			t.Fatal("password material exposed")
		}
		return result.AccessToken, result.SessionInfo.ID
	}
	call(jf, "GET", "/System/Info/Public", "", "", 200)
	w := call(em, "GET", "/Users/Public", "", "", 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("public account enumeration")
	}
	call(jf, "POST", "/Users/AuthenticateByName", "", `{"Username":"shared","Pw":"old shared password"}`, 401)
	call(jf, "POST", "/Users/AuthenticateByName", "", `{} {}`, 400)
	at, as := login(jf, alice)
	at2, as2 := login(jf, alice)
	bt, _ := login(jf, bob)
	et, _ := login(em, alice)
	if at == at2 || as == as2 || at == bt || at == et {
		t.Fatal("sessions not independent")
	}
	for _, x := range []struct{ token, id string }{{at, alice.ID}, {bt, bob.ID}} {
		w := call(jf, "GET", "/Users/Me", x.token, "", 200)
		var user struct{ ID string }
		if err := json.Unmarshal(w.Body.Bytes(), &user); err != nil || user.ID != x.id {
			t.Fatal("wrong current user")
		}
	}
	// Simultaneous requests must never mutate the shared adapter principal.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		token, userID := at, alice.ID
		if i%2 == 1 {
			token, userID = bt, bob.ID
		}
		wg.Add(1)
		go func(token, userID string) {
			defer wg.Done()
			for j := 0; j < 4; j++ {
				r := httptest.NewRequest(http.MethodGet, "/Users/Me", nil)
				r.Header.Set("X-Emby-Token", token)
				w := httptest.NewRecorder()
				jf.ServeHTTP(w, r)
				var user struct{ ID string }
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &user) != nil || user.ID != userID {
					t.Error("concurrent request returned wrong identity")
					return
				}
			}
		}(token, userID)
	}
	wg.Wait()
	call(jf, "GET", "/Users/"+alice.ID, bt, "", 403)
	call(jf, "GET", "/Users/"+bob.ID, at, "", 403)
	call(jf, "GET", "/Items?UserId="+alice.ID+"&userid="+bob.ID, at, "", 403)
	call(jf, "GET", "/UserViews?UserId="+bob.ID, at, "", 403)
	call(jf, "GET", "/Items", legacy.Token, "", 401)
	call(jf, "GET", "/Items", et, "", 401)
	call(em, "GET", "/Items", at, "", 401)
	call(em, "GET", "/Items", et, "", 200)
	call(jf, "GET", "/Items/"+id+"/Images/Primary", "", "", 401)
	call(jf, "GET", "/Items/"+id+"/Images/Primary", at, "", 200)
	for _, pair := range []struct {
		h     *Adapter
		token string
	}{{jf, at}, {em, et}} {
		w := call(pair.h, "POST", "/Items/"+id+"/PlaybackInfo", pair.token, "{}", 200)
		var info struct {
			MediaSources []struct{ ID, DirectStreamUrl string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || len(info.MediaSources) != 1 {
			t.Fatal("invalid playback info")
		}
		if info.MediaSources[0].ID != source || strings.Contains(info.MediaSources[0].DirectStreamUrl, "api_key=") || strings.Contains(info.MediaSources[0].DirectStreamUrl, pair.token) {
			t.Fatal("unexpected playback grant or token")
		}
		stream := "/Videos/" + id + "/stream?MediaSourceId=" + source
		call(pair.h, "GET", stream, "", "", 401)
		call(pair.h, "GET", stream+"&api_key="+url.QueryEscape(legacy.StreamGrantFor(pair.h.streamProtocol(), id, source, time.Now().Add(time.Hour))), "", "", 401)
		// Even a grant computed from a valid user bearer is not accepted in Phase 2b.
		userGrant := (auth.Credentials{Token: pair.token}).StreamGrantFor(pair.h.streamProtocol(), id, source, time.Now().Add(time.Hour))
		call(pair.h, "GET", stream+"&api_key="+url.QueryEscape(userGrant), "", "", 401)
		call(pair.h, "GET", "/Videos/"+id+"/stream?MediaSourceId="+url.QueryEscape("dfsrc1."+source+"."+userGrant), "", "", 401)
		r := httptest.NewRequest("GET", stream, nil)
		r.Header.Set("X-Emby-Token", pair.token)
		r.Header.Set("Range", "bytes=2-4")
		w = httptest.NewRecorder()
		pair.h.ServeHTTP(w, r)
		if w.Code != 206 || w.Body.String() != "234" {
			t.Fatalf("authenticated range failed: %d", w.Code)
		}
		call(pair.h, "GET", stream+"&api_key="+url.QueryEscape(pair.token), "", "", 200)
	}
	// Phase 2c grant-enabled adapters use the same database and session service.
	const grantSecret = "a dedicated test-only signing secret for playback grants"
	gj, err := NewMultiuserAdapterWithGrants(base, svc, grantSecret)
	if err != nil {
		t.Fatal(err)
	}
	ge, err := NewMultiuserAdapterWithGrants(&Adapter{Store: lib, Credentials: legacy, ProductName: "Emby Server"}, svc, grantSecret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewMultiuserAdapterWithGrants(base, svc, "short"); err == nil {
		t.Fatal("weak grant secret accepted")
	}
	stream := "/Videos/" + id + "/stream?MediaSourceId=" + source
	grantInfo := func(h *Adapter, token string) (string, string) {
		t.Helper()
		w := call(h, "POST", "/Items/"+id+"/PlaybackInfo", token, "{}", 200)
		var info struct {
			MediaSources []struct{ ID, DirectStreamUrl string }
		}
		if json.Unmarshal(w.Body.Bytes(), &info) != nil || len(info.MediaSources) != 1 || strings.Contains(w.Body.String(), token) {
			t.Fatal("invalid grant playback info")
		}
		u, err := url.Parse(info.MediaSources[0].DirectStreamUrl)
		if err != nil || !strings.HasPrefix(u.Query().Get("api_key"), "df3.") || u.Query().Get("MediaSourceId") != source {
			t.Fatal("missing scoped playback URL")
		}
		return u.Query().Get("api_key"), info.MediaSources[0].ID
	}
	ag, signed := grantInfo(gj, at)
	a2g, _ := grantInfo(gj, at2)
	bg, _ := grantInfo(gj, bt)
	eg, _ := grantInfo(ge, et)
	grantURL := func(g string) string { return stream + "&api_key=" + url.QueryEscape(g) }
	signedURL := "/Videos/" + id + "/stream?MediaSourceId=" + url.QueryEscape(signed)
	if !strings.HasPrefix(signed, "dfsrc2."+source+".") {
		t.Fatal("missing signed source")
	}
	call(gj, "GET", grantURL(ag), "", "", 200)
	call(gj, "HEAD", grantURL(ag), "", "", 200)
	call(gj, "GET", signedURL, "", "", 200)
	call(gj, "GET", signedURL, at, "", 200)
	call(gj, "GET", signedURL, bt, "", 403)
	call(ge, "GET", grantURL(eg), "", "", 200)
	call(ge, "GET", grantURL(ag), "", "", 401)
	call(gj, "GET", grantURL(eg), "", "", 401)
	call(gj, "GET", "/Items?api_key="+url.QueryEscape(ag), "", "", 401)
	call(gj, "GET", "/Items/"+id+"/Images/Primary?api_key="+url.QueryEscape(ag), "", "", 401)
	call(gj, "POST", grantURL(ag), "", "", 401)
	call(gj, "GET", grantURL(ag)+"&UserId="+bob.ID, "", "", 403)
	call(gj, "GET", grantURL(ag)+"&mediasourceid="+source, "", "", 401)
	call(gj, "GET", strings.Replace(grantURL(ag), id, library.ID("another item"), 1), "", "", 401)
	call(gj, "GET", strings.Replace(grantURL(ag), source, library.ID("another source"), 1), "", "", 401)
	call(gj, "GET", grantURL(ag)+"0", "", "", 401)
	rangeRequest := httptest.NewRequest("GET", grantURL(ag), nil)
	rangeRequest.Header.Set("Range", "bytes=2-4")
	rangeResponse := httptest.NewRecorder()
	gj.ServeHTTP(rangeResponse, rangeRequest)
	if rangeResponse.Code != 206 || rangeResponse.Body.String() != "234" {
		t.Fatal("grant range request failed")
	}
	call(jf, "POST", "/Sessions/Logout", at, "", 204)
	call(gj, "GET", grantURL(ag), "", "", 401)
	call(gj, "GET", signedURL, "", "", 401)
	call(gj, "GET", grantURL(a2g), "", "", 200)
	call(jf, "GET", "/Users/Me", at, "", 401)
	call(jf, "GET", "/Users/Me", at2, "", 200)
	call(em, "GET", "/Users/Me", et, "", 200)
	bob.Disabled = true
	if _, err := db.Update(ctx, bob); err != nil {
		t.Fatal(err)
	}
	call(jf, "GET", "/Users/Me", bt, "", 401)
	call(gj, "GET", grantURL(bg), "", "", 401)
	alice.PasswordHash, err = identity.HashPassword("changed test media password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Update(ctx, alice); err != nil {
		t.Fatal(err)
	}
	call(jf, "GET", "/Users/Me", at2, "", 401)
	call(em, "GET", "/Users/Me", et, "", 401)
	call(gj, "GET", grantURL(a2g), "", "", 401)
	call(ge, "GET", grantURL(eg), "", "", 401)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	call(jf, "GET", "/Items", at2, "", 503)
	call(gj, "GET", grantURL(a2g), "", "", 503)
	// The shared adapter remains unchanged and cannot be mutated by requests.
	if base.Credentials != legacy || !base.PublicArtwork || !base.PublicUser || !base.SignedSourceIDs {
		t.Fatal("legacy adapter mutated")
	}
	call(base, "GET", "/Items", legacy.Token, "", 200)
}
