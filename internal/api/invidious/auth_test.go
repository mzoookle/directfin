package invidious

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type fakeAuthorizer struct {
	key      string
	status   int
	revision int64
}

func (f *fakeAuthorizer) Authorize(_ context.Context, key string) (GrantSubject, int) {
	if key != f.key {
		return GrantSubject{}, 401
	}
	return GrantSubject{UserID: strings.Repeat("a", 32), Revision: f.revision, Digest: sha256.Sum256([]byte(key))}, f.status
}
func (f *fakeAuthorizer) Validate(_ context.Context, s GrantSubject) int {
	if s.UserID != strings.Repeat("a", 32) || s.Revision != f.revision || s.Digest != sha256.Sum256([]byte(f.key)) {
		return 401
	}
	return f.status
}
func TestMultiuserPlaybackAuthorization(t *testing.T) {
	var mediaCalls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(KeyHeader) != "" {
			t.Error("key leaked")
		}
		switch r.URL.Path {
		case "/api/v1/videos/abcdefghijk":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"videoId":"abcdefghijk","formatStreams":[{"url":"/videoplayback?x=1"}]}`))
		case "/videoplayback":
			mediaCalls++
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("media"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	f := &fakeAuthorizer{key: "per-user-key", revision: 1}
	c := Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}
	a, err := NewMultiuser(c, f)
	if err != nil {
		t.Fatal(err)
	}
	req := func(path, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := previewRequest(a, "GET", path, key, "")
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	req("/api/v1/stats", testKey, 401)
	req("/api/v1/stats", f.key, 200)
	req("/api/v1/auth/history", f.key, 404)
	w := req("/api/v1/videos/abcdefghijk", f.key, 200)
	var v struct{ FormatStreams []struct{ URL string } }
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.FormatStreams) != 1 {
		t.Fatal("no stream")
	}
	u, err := url.Parse(v.FormatStreams[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	path := u.RequestURI()
	req(path, "", 200)
	req(path, f.key, 200)
	req(path, "other-user-key", 401)
	f.status = 403
	req("/api/v1/stats", f.key, 403)
	req(path, "", 403)
	f.status = 503
	req(path, "", 503)
	f.status = 0
	f.revision++
	req(path, "", 401)
	f.revision--
	f.key = "rotated"
	req(path, "", 401)
	req("/api/v1/stats", "per-user-key", 401)
	req("/api/v1/stats", f.key, 200)
	if mediaCalls != 2 {
		t.Fatalf("unauthorized upstream requests: %d", mediaCalls)
	}
	legacy, err := New(Config{Upstream: upstream.URL, PublicURL: c.PublicURL, Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	if got := previewRequest(legacy, "GET", path, "", "").Code; got != 401 {
		t.Fatal("cross-mode grant accepted", got)
	}
	if _, err := New(c); err == nil {
		t.Fatal("missing auth backend accepted")
	}
	c.Key = testKey
	if _, err := NewMultiuser(c, f); err == nil {
		t.Fatal("preview fallback accepted")
	}
	c.Key = ""
	c.GrantSecret = strings.Repeat("0", 64)
	if _, err := NewMultiuser(c, f); err == nil {
		t.Fatal("zero secret accepted")
	}
}
