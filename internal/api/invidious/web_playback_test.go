package invidious

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebPlaybackSessionGrant(t *testing.T) {
	var mediaCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get(KeyHeader) != "" {
			t.Error("credentials forwarded")
		}
		switch r.URL.Path {
		case "/api/v1/videos/abcdefghijk":
			if r.URL.Query().Get("local") != "true" {
				t.Error("expected local=true")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"videoId":"abcdefghijk","title":"Example","author":"Channel","formatStreams":[{"itag":"22","type":"video/mp4","url":"https://unapproved.example/videoplayback?x=bad"},{"itag":18,"type":"video/mp4; codecs=\"avc1.42001E, mp4a.40.2\"","url":"/videoplayback?x=private"}]}`))
		case "/videoplayback":
			mediaCalls.Add(1)
			if r.URL.Query().Get("x") != "private" {
				t.Error("incorrect upstream query")
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Accept-Ranges", "bytes")
			if r.Header.Get("Range") == "bytes=2-3" {
				w.Header().Set("Content-Range", "bytes 2-3/4")
				w.Header().Set("Content-Length", "2")
				w.WriteHeader(206)
				if r.Method != "HEAD" {
					_, _ = w.Write([]byte("cd"))
				}
				return
			}
			w.Header().Set("Content-Length", "4")
			if r.Method != "HEAD" {
				_, _ = w.Write([]byte("abcd"))
			}
		default:
			t.Error("unexpected upstream request")
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	a, err := NewMultiuser(Config{Upstream: upstream.URL, AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), PublicURL: "https://directfin.example"}, webBrowseAuth{})
	if err != nil {
		t.Fatal(err)
	}
	user := strings.Repeat("a", 32)
	v, status := a.WebPlayback(context.Background(), "abcdefghijk", user)
	if status != 200 || v.Quality != "360p" || v.Token == "" || v.Title != "Example" {
		t.Fatalf("unexpected playback: %d %s", status, v.Quality)
	}
	if _, _, err := a.openMedia(v.Token); err == nil {
		t.Fatal("web grant accepted by external API")
	}
	if _, ok := a.openWebMedia(v.Token, strings.Repeat("b", 32)); ok {
		t.Fatal("cross-account grant accepted")
	}
	if _, ok := a.openWebMedia("!"+v.Token, user); ok {
		t.Fatal("tampered grant accepted")
	}
	if _, status := a.WebPlayback(context.Background(), "../private", user); status != 400 {
		t.Fatal(status)
	}
	for _, tc := range []struct {
		method, account, byteRange string
		status                     int
		body                       string
	}{{"GET", user, "", 200, "abcd"}, {"GET", user, "bytes=2-3", 206, "cd"}, {"HEAD", user, "bytes=2-3", 206, ""}, {"GET", user, "bytes=0-1,2-3", 400, ""}, {"GET", strings.Repeat("b", 32), "", 401, ""}} {
		req := httptest.NewRequest(tc.method, "/browse/youtube/stream?df="+v.Token, nil)
		req.Header.Set("Cookie", "secret=browser")
		req.Header.Set("Authorization", "secret")
		if tc.byteRange != "" {
			req.Header.Set("Range", tc.byteRange)
		}
		w := httptest.NewRecorder()
		a.WebStream(w, req, tc.account, func() bool { return true })
		if w.Code != tc.status || (tc.status < 300 && w.Body.String() != tc.body) {
			t.Fatalf("%s %s: status %d body %q", tc.method, tc.byteRange, w.Code, w.Body.String())
		}
		if tc.status == 206 && w.Header().Get("Content-Range") != "bytes 2-3/4" {
			t.Fatal("missing content range")
		}
	}
	if mediaCalls.Load() != 3 {
		t.Fatal("invalid request reached upstream")
	}
	w := httptest.NewRecorder()
	a.WebStream(w, httptest.NewRequest("GET", "/browse/youtube/stream?df="+v.Token, nil), user, func() bool { http.Error(w, "Forbidden", 403); return false })
	if w.Code != 403 || strings.Contains(w.Body.String(), "abcd") {
		t.Fatal("revoked permission disclosed media")
	}
}
