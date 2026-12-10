package server

import (
	"directfin/internal/config"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRemoteMusicSubsonicIntegration(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/api/v1/search":
			fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghijk","title":"Local Song","author":"Artist - Topic","lengthSeconds":120},{"type":"video","videoId":"abcdefghij2","title":"Remote Song","author":"Artist","lengthSeconds":120}]`)
		case "/api/v1/videos/abcdefghij2":
			fmt.Fprint(w, `{"videoId":"abcdefghij2","title":"Remote Song","author":"Artist","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/mp4","bitrate":"128000","url":"/companion/videoplayback?signature=example"}]}`)
		case "/companion/videoplayback":
			if r.Header.Get("Range") != "bytes=0-3" {
				t.Error("range not forwarded")
			}
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Content-Range", "bytes 0-3/8")
			w.WriteHeader(206)
			fmt.Fprint(w, "test")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}, Music: &library.Music{Tracks: map[string]*library.Track{"local": {ID: "local", Title: "Local Song", Artist: "Artist", Path: "/unused/local.flac"}}}})
	c := config.Config{Subsonic: true, Username: "media", Password: "test-password", InvidiousOrigin: upstream.URL, RemoteMusicMode: "combined"}
	monitor := newMonitor(c, store)
	query := url.Values{"u": {"media"}, "p": {"test-password"}, "f": {"json"}, "query": {"Artist"}, "songCount": {"40"}}
	req := func(cmd string, auth bool, byteRange string) *httptest.ResponseRecorder {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		if !auth {
			q.Del("p")
		}
		r := httptest.NewRequest("GET", "/rest/"+cmd+"?"+q.Encode(), nil)
		r.Header.Set("Range", byteRange)
		w := httptest.NewRecorder()
		monitor.ServeHTTP(w, r)
		return w
	}
	if w := req("search3", false, ""); !strings.Contains(w.Body.String(), `"code":40`) || requests.Load() != 0 {
		t.Fatal("unauthenticated upstream access", w.Body.String())
	}
	w := req("search3", true, "")
	body := w.Body.String()
	local := strings.Index(body, `"id":"local"`)
	remote := strings.Index(body, `"id":"yt:abcdefghij2"`)
	if local < 0 || remote <= local || strings.Contains(body, `"id":"yt:abcdefghijk"`) {
		t.Fatal("bad local-first results", body)
	}
	query.Set("id", "yt:abcdefghij2")
	if w = req("getSong", true, ""); !strings.Contains(w.Body.String(), `"title":"Remote Song"`) {
		t.Fatal(w.Body.String())
	}
	if w = req("stream", true, "bytes=0-3"); w.Code != 206 || w.Body.String() != "test" || w.Header().Get("Content-Type") != "audio/mp4" {
		t.Fatal(w.Code, w.Body.String())
	}
	before := requests.Load()
	if w = req("download", true, ""); !strings.Contains(w.Body.String(), `"code":70`) || requests.Load() != before {
		t.Fatal("remote download allowed", w.Body.String())
	}
	c.RemoteMusicMode = "fallback"
	monitor = newMonitor(c, store)
	if w = req("search3", true, ""); strings.Contains(w.Body.String(), `yt:`) || requests.Load() != before {
		t.Fatal("fallback searched despite local match", w.Body.String())
	}
	query.Set("query", "missing")
	if w = req("search3", true, ""); !strings.Contains(w.Body.String(), `yt:abcdefghij2`) {
		t.Fatal("fallback missing remote result", w.Body.String())
	}
	c.InvidiousOrigin = ""
	monitor = newMonitor(c, store)
	before = requests.Load()
	if w = req("search3", true, ""); strings.Contains(w.Body.String(), `yt:`) || requests.Load() != before {
		t.Fatal("disabled provider contacted upstream", w.Body.String())
	}
}
