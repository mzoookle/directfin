package subsonic

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type previewAuthFunc func(context.Context, url.Values) (identity.Principal, error)

func (f previewAuthFunc) AuthenticateMusic(ctx context.Context, q url.Values) (identity.Principal, error) {
	return f(ctx, q)
}
func TestMultiuserAuthPreview(t *testing.T) {
	var calls int
	a := &multiuserAuthPreview{slots: make(chan struct{}, 16), credentials: previewAuthFunc(func(_ context.Context, q url.Values) (identity.Principal, error) {
		calls++
		switch {
		case q.Get("apiKey") != "" && q.Get("u") != "":
			return identity.Principal{}, identity.ErrSubsonicConflict
		case q.Get("apiKey") == "bad":
			return identity.Principal{}, identity.ErrSubsonicKey
		case q.Get("p") == "outage":
			return identity.Principal{}, errors.New("private database detail")
		case q.Get("apiKey") == "valid-key" || (q.Get("u") == "alice" && q.Get("p") == "valid-password"):
			return identity.Principal{ID: "alice-id", Username: "alice", Role: identity.RoleAdmin}, nil
		default:
			return identity.Principal{}, identity.ErrUnauthorized
		}
	})}
	call := func(method, path, body string, status int, parts ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("status=%d want=%d", w.Code, status)
		}
		for _, p := range parts {
			if !strings.Contains(w.Body.String(), p) {
				t.Fatalf("missing %q: %s", p, w.Body.String())
			}
		}
		if strings.Contains(w.Body.String(), "private database detail") {
			t.Fatal("private error leaked")
		}
		return w
	}
	call("GET", "/rest/getOpenSubsonicExtensions.view?f=json", "", 200, `"apiKeyAuthentication"`, `"versions":[1]`)
	call("GET", "/rest/getOpenSubsonicExtensions", "", 200, `name="apiKeyAuthentication"`, `<versions>1</versions>`)
	if calls != 0 {
		t.Fatal("public discovery called credential backend")
	}
	call("GET", "/rest/ping?f=json", "", 200, `"code":40`)
	call("GET", "/rest/ping?f=json&u=alice&apiKey=valid-key", "", 200, `"code":43`)
	call("GET", "/rest/ping?f=json&apiKey=bad", "", 200, `"code":44`)
	call("GET", "/rest/ping?f=json&u=alice&p=outage", "", 503, "Authentication unavailable")
	call("POST", "/rest/ping.view?f=json", "u=alice&p=valid-password", 200, `"status":"ok"`)
	call("GET", "/rest/tokenInfo.view?f=json&apiKey=valid-key", "", 200, `"username":"alice"`)
	call("GET", "/rest/tokenInfo?f=json&u=alice&p=valid-password", "", 200, `"code":44`)
	call("GET", "/rest/getUser?f=json&apiKey=valid-key&username=alice", "", 200, `"username":"alice"`, `"adminRole":false`)
	call("GET", "/rest/getUser?f=json&apiKey=valid-key&username=bob", "", 200, `"code":50`)
	for _, cmd := range []string{"stream", "download", "getCoverArt", "getArtists", "search3", "getLyricsBySongId", "createPlaylist"} {
		call("GET", "/rest/"+cmd+"?f=json&apiKey=valid-key", "", 200, `"code":0`)
	}
	call("GET", "/not-rest/ping?apiKey=valid-key", "", 404)
	call("PUT", "/rest/ping?apiKey=valid-key", "", 405)
	call("GET", "/rest/ping?apiKey=%zz", "", 200, `code="10"`)
}
