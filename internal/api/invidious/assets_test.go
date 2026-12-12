package invidious

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCompatibilityAssets(t *testing.T) {
	const alias = "https://upstream.example"
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credential leak")
		}
		switch r.URL.Path {
		case "/api/v1/videos/" + videoID:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"videoId":%q,"captions":[{"label":"English","url":%q},{"url":"https://evil.example/api/v1/captions/abcdefghijk"},{"url":"/api/v1/captions/12345678901"},{"url":"/login"}],"storyboards":[{"url":"/api/v1/storyboards/abcdefghijk?width=80&height=45"}],"videoThumbnails":[{"url":%q}]}`, videoID, alias+"/api/v1/captions/"+videoID+"?label=English", alias+"/vi/"+videoID+"/mqdefault.jpg")
		case "/api/v1/captions/" + videoID, "/companion/api/v1/captions/" + videoID:
			if r.URL.Query().Get("label") != "English" {
				t.Error("caption query lost")
			}
			w.Header().Set("Content-Type", "text/vtt; charset=UTF-8")
			fmt.Fprint(w, "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nHello\n")
		case "/api/v1/transcripts/" + videoID:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"transcripts":[{"url":"/api/v1/transcripts/abcdefghijk?lang=en&autogen"},{"url":"//evil.example/api/v1/transcripts/abcdefghijk"}]}`)
		case "/api/v1/storyboards/" + videoID:
			w.Header().Set("Content-Type", "text/vtt")
			host := alias
			if r.URL.Query().Has("bad") {
				host = "https://evil.example"
			}
			fmt.Fprintf(w, "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n%s/sb/i/abcdefghijk/storyboard3/M0.jpg?sigh=abc#xywh=0,0,80,45\n\n", host)
		case "/sb/i/abcdefghijk/storyboard3/M0.jpg", "/ggpht/ytc/abc=s100-c", "/pl_c/PLabc/default.jpg", "/s_p/PLabc/default.jpg", "/tvfilm_banner/abc/default.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("image"))
		case "/api/v1/resolveurl":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"videoId":"abcdefghijk"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	a, e := New(Config{Upstream: up.URL, Key: testKey, PublicURL: "https://directfin.example", UpstreamPublicURL: alias})
	if e != nil {
		t.Fatal(e)
	}
	w := previewRequest(a, "GET", "/api/v1/videos/"+videoID, testKey, "")
	var v struct{ Captions, Storyboards, VideoThumbnails []struct{ URL string } }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Captions) != 1 || len(v.Storyboards) != 1 || len(v.VideoThumbnails) != 1 || v.Captions[0].URL != "/api/v1/captions/abcdefghijk?label=English" || v.VideoThumbnails[0].URL != "/vi/abcdefghijk/mqdefault.jpg" {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, path := range []string{v.Captions[0].URL, "/companion/api/v1/captions/abcdefghijk?label=English", "/api/v1/transcripts/abcdefghijk", v.Storyboards[0].URL, "/sb/i/abcdefghijk/storyboard3/M0.jpg?sigh=abc", "/ggpht/ytc/abc=s100-c", "/pl_c/PLabc/default.jpg", "/s_p/PLabc/default.jpg", "/tvfilm_banner/abc/default.jpg", "/api/v1/resolveurl?url=https%3A%2F%2Fyoutu.be%2Fabcdefghijk"} {
		w = previewRequest(a, "GET", path, testKey, "")
		if w.Code != 200 || strings.Contains(w.Body.String(), "evil.example") || strings.Contains(w.Body.String(), alias) {
			t.Fatal(path, w.Code, w.Body.String())
		}
		if strings.Contains(path, "/storyboards/") && !strings.Contains(w.Body.String(), "https://directfin.example/sb/i/abcdefghijk/storyboard3/M0.jpg?sigh=abc#xywh=0,0,80,45") {
			t.Fatal(w.Body.String())
		}
		if strings.Contains(path, "/transcripts/") && !strings.Contains(w.Body.String(), "lang=en&autogen") && !strings.Contains(w.Body.String(), `lang=en\u0026autogen`) {
			t.Fatal(w.Body.String())
		}
	}
	w = previewRequest(a, "GET", v.Storyboards[0].URL+"&bad=1", testKey, "")
	if w.Code != 502 {
		t.Fatal(w.Code)
	}
	before := calls.Load()
	for _, tc := range []struct {
		path, key string
		status    int
	}{
		{v.Captions[0].URL, "", 401}, {v.Storyboards[0].URL, "", 401}, {"/sb/i/abcdefghijk/storyboard3/M0.jpg", "", 401}, {"/api/v1/resolveurl?url=http%3A%2F%2F127.0.0.1", testKey, 400}, {"/api/v1/resolveurl?url=https%3A%2F%2Fyoutube.com.evil.example", testKey, 400}, {"/api/v1/resolveurl?url=https%3A%2F%2Fyoutube.com&url=https%3A%2F%2Fexample.com", testKey, 400}, {"/companion/admin", testKey, 404}, {"/api/v1/auth/history", testKey, 404}, {"/pl_c/abc/..", testKey, 404}, {"/watch?v=abcdefghijk", testKey, 404},
	} {
		w = previewRequest(a, "GET", tc.path, tc.key, "")
		if w.Code != tc.status {
			t.Errorf("%s got %d want %d", tc.path, w.Code, tc.status)
		}
	}
	if calls.Load() != before {
		t.Fatal("rejected request reached upstream")
	}
}

func TestStoryboardRejectsUnsafeReferences(t *testing.T) {
	a, e := New(Config{Upstream: "https://upstream.example", Key: testKey, PublicURL: "https://directfin.example"})
	if e != nil {
		t.Fatal(e)
	}
	base := *a.origin
	base.Path = "/api/v1/storyboards/" + videoID
	for _, raw := range []string{"/sb/i/12345678901/storyboard3/M0.jpg#xywh=0,0,80,45", "/login#xywh=0,0,80,45", "//evil.example/sb/i/abcdefghijk/storyboard3/M0.jpg#xywh=0,0,80,45", "/sb/i/abcdefghijk/storyboard3/M0.jpg#invalid", "/sb/i/abcdefghijk/storyboard3/M0.jpg#xywh=0,0,80,45\nhttps://evil.example/", ""} {
		if _, err := a.rewriteStoryboard([]byte("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n"+raw+"\n"), &base); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestAssetResponseBoundaries(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		case "html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html>login</html>")
		case "redirect":
			http.Redirect(w, r, "/login", 302)
		case "oversize":
			w.Header().Set("Content-Type", "text/vtt")
			fmt.Fprint(w, strings.Repeat("a", maxBody+1))
		case "transcript":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"transcript":{"body":[{"line":"hello","startMs":0,"endMs":1000}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	a, e := New(Config{Upstream: up.URL, Key: testKey, PublicURL: "https://directfin.example"})
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"html", "redirect", "oversize"} {
		w := previewRequest(a, "GET", "/api/v1/captions/"+videoID+"?mode="+mode, testKey, "")
		if w.Code != 502 || w.Header().Get("Location") != "" || strings.Contains(w.Body.String(), "<html>") {
			t.Fatal(mode, w.Code)
		}
	}
	w := previewRequest(a, "GET", "/api/v1/transcripts/"+videoID+"?mode=transcript", testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"line":"hello"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
