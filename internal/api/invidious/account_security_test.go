package invidious

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type accountSecurityAuth struct {
	fakeAuthorizer
	validationStatus int
}

func (a *accountSecurityAuth) Validate(ctx context.Context, s GrantSubject) int {
	if a.validationStatus != 0 {
		return a.validationStatus
	}
	return a.fakeAuthorizer.Validate(ctx, s)
}

type blockingHistory struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingHistory) History(ctx context.Context, _ GrantSubject, _, _ string, _ bool, _ string) ([]string, int) {
	b.entered <- struct{}{}
	select {
	case <-b.release:
		return []string{}, 0
	case <-ctx.Done():
		return nil, 503
	}
}
func TestAccountAdmissionAndSessionSecurity(t *testing.T) {
	auth := &accountSecurityAuth{fakeAuthorizer: fakeAuthorizer{key: "private-key", revision: 1}}
	a, err := NewMultiuser(Config{Upstream: "https://upstream.example", PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	b := &blockingHistory{make(chan struct{}, accountRequestLimit), make(chan struct{})}
	if err = a.EnableHistory(b); err != nil {
		t.Fatal(err)
	}
	req := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set(KeyHeader, auth.key)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "SID", Value: cookie})
		}
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	auth.validationStatus = 401
	if w := req("POST", "/login?type=invidious", "email=directfin&password=private-key", ""); w.Code != 401 || w.Header().Get("Set-Cookie") != "" {
		t.Fatal("revoked login minted cookie", w.Code)
	}
	auth.validationStatus = 0
	login := req("POST", "/login?type=invidious", "email=directfin&password=private-key", "")
	if login.Code != 302 {
		t.Fatal(login.Code)
	}
	sid := login.Result().Cookies()[0].Value
	root := "/api/v1/auth/history"
	subject, _ := auth.Authorize(context.Background(), auth.key)
	raw, _ := json.Marshal(historySession{subject, time.Now().Add(-time.Hour).Unix()})
	nonce := make([]byte, a.grants.NonceSize()) // isolated test key/nonce, never production
	expired := base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, []byte(historyCookieAAD+a.public.String())))
	tampered, _ := base64.RawURLEncoding.DecodeString(sid)
	tampered[len(tampered)-1] ^= 1
	for _, token := range []string{expired, base64.RawURLEncoding.EncodeToString(tampered)} {
		if w := req("GET", root, "", token); w.Code != 401 {
			t.Fatal("invalid session accepted", w.Code)
		}
	}
	if w := req("GET", root, "unexpected", sid); w.Code != 400 {
		t.Fatal("GET body accepted", w.Code)
	}
	done := make(chan int, accountRequestLimit)
	for i := 0; i < accountRequestLimit; i++ {
		go func() { done <- req("GET", root, "", sid).Code }()
	}
	for i := 0; i < accountRequestLimit; i++ {
		select {
		case <-b.entered:
		case <-time.After(2 * time.Second):
			t.Fatal("backend admission timeout")
		}
	}
	if w := req("GET", root, "", sid); w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Fatal("account overload", w.Code)
	}
	if w := req("GET", root, "", ""); w.Code != 401 {
		t.Fatal("missing session must fail before gate", w.Code)
	}
	close(b.release)
	for i := 0; i < accountRequestLimit; i++ {
		if code := <-done; code != 200 {
			t.Fatal(code)
		}
	}
	if w := req("GET", root, "", sid); w.Code != 200 {
		t.Fatal("slots not released", w.Code)
	}
}

func TestPlaylistJSONUnambiguous(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"title":"Favorites","privacy":"private"}`, true},
		{`{"title":"A","title":"B","privacy":"private"}`, false},
		{`{"title":"A","TITLE":"B","privacy":"private"}`, false},
		{`{"title":"A","\u0074itle":"B","privacy":"private"}`, false},
		{`{"title":"A","privacy":"public","privacy":"private"}`, false},
		{`{"title":"A","privacy":"private","unknown":true}`, false},
		{`{"title":"A","privacy":"private"} {}`, false},
		{`null`, false}, {`[]`, false}, {`{"title":"` + string([]byte{0xff}) + `","privacy":"private"}`, false},
		{`{"title":"` + strings.Repeat("x", 2048) + `","privacy":"private"}`, false},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/playlists", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		var dst struct {
			Title   string `json:"title"`
			Privacy string `json:"privacy"`
		}
		if ok := playlistJSON(httptest.NewRecorder(), r, &dst, 2048); ok != tc.valid {
			t.Fatalf("unexpected JSON validity: %q", tc.body[:min(len(tc.body), 100)])
		}
	}
}

func TestPlaylistJSONUnicodeFold(t *testing.T) {
	r := httptest.NewRequest("PUT", "/api/v1/auth/playlists/example/videos", strings.NewReader(`{"indexIds":[],"indexIdſ":[]}`))
	r.Header.Set("Content-Type", "application/json")
	var dst struct {
		Order []string `json:"indexIds"`
	}
	if playlistJSON(httptest.NewRecorder(), r, &dst, 2048) {
		t.Fatal("Unicode alias accepted")
	}
}
