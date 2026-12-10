package subsonic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testVideo = "abcdefghijk"

func TestRemoteSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search" || r.URL.Query().Get("q") != "Example & music" || r.URL.Query().Get("type") != "video" {
			t.Errorf("unexpected search request: %s", r.URL)
		}
		fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghijk","title":"Existing","author":"Artist - Topic","lengthSeconds":123},{"type":"video","videoId":"abcdefghij2","title":"New","author":"Artist","lengthSeconds":123},{"type":"video","videoId":"abcdefghij2","title":"New","author":"Artist","lengthSeconds":123},{"type":"video","videoId":"abcdefghij3","title":"Live","author":"Artist","lengthSeconds":123,"liveNow":true},{"type":"video","videoId":"abcdefghij4","title":"Paid","author":"Artist","lengthSeconds":123,"premium":true},{"type":"playlist","videoId":"abcdefghij5","title":"Not a song","lengthSeconds":123}]`)
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined")
	res := p.search(context.Background(), "Example &", map[string]bool{remoteKey("Existing", "Artist"): true})
	if len(res) != 1 || res[0]["id"] != "yt:abcdefghij2" || res[0]["contentType"] != "audio/mp4" {
		t.Fatalf("unexpected results: %#v", res)
	}
	if got := p.search(context.Background(), "", nil); len(got) != 0 {
		t.Fatal(got)
	}
}
func TestRemoteAudioAndRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.Query().Has("p") {
			t.Error("forwarded credentials")
		}
		switch r.URL.Path {
		case "/api/v1/videos/" + testVideo:
			if r.URL.Query().Get("local") != "true" {
				t.Error("missing local proxy flag")
			}
			fmt.Fprintf(w, `{"videoId":"%s","title":"Song","author":"Artist","lengthSeconds":120,"adaptiveFormats":[{"type":"video/mp4","url":"/videoplayback?bad=1","bitrate":"900000"},{"type":"audio/webm","url":"/videoplayback?bad=2","bitrate":"900000"},{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"https://untrusted.example/videoplayback","bitrate":"900000"},{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/companion/videoplayback?sig=test","bitrate":"128000"}]}`, testVideo)
		case "/companion/videoplayback":
			if r.URL.Query().Get("sig") != "test" || r.Header.Get("Range") != "bytes=4-7" {
				t.Error("wrong stream or range")
			}
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Content-Range", "bytes 4-7/10")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			fmt.Fprint(w, "abcd")
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined")
	r := httptest.NewRequest("GET", "/rest/stream?id=yt:"+testVideo+"&p=secret", nil)
	r.Header.Set("Range", "bytes=4-7")
	r.Header.Set("Authorization", "secret")
	r.Header.Set("Cookie", "secret")
	w := httptest.NewRecorder()
	if err := p.stream(w, r, testVideo); err != nil {
		t.Fatal(err)
	}
	if w.Code != 206 || w.Body.String() != "abcd" || w.Header().Get("Content-Range") != "bytes 4-7/10" {
		t.Fatalf("wrong response: %v %s", w.Result(), w.Body)
	}
}
func TestRemoteRejectURL(t *testing.T) {
	p := NewRemoteMusic("https://example.test", "combined")
	for _, s := range []string{"https://evil.test/videoplayback", "//evil.test/videoplayback", "http://example.test/videoplayback", "https://user@example.test/videoplayback", "/admin", "/videoplayback#x", "/companion/%76ideoplayback", "https://example.test:443/videoplayback"} {
		if p.mediaURL(s) != nil {
			t.Error("accepted " + s)
		}
	}
	for _, s := range []string{"/videoplayback?x=1", "https://example.test/companion/videoplayback?x=1"} {
		if p.mediaURL(s) == nil {
			t.Error("rejected " + s)
		}
	}
	for _, s := range []string{"yt:../admin", "yt:short", "localtrack", "yt:abcdefghijk/"} {
		if _, ok := remoteVideoID(s); ok {
			t.Error("accepted " + s)
		}
	}
}
func TestRemoteRejectRedirectAndHTML(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/search":
			http.Redirect(w, r, "/private", 302)
		case "/vi/" + testVideo + "/mqdefault.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			fmt.Fprint(w, "<!DOCTYPE html><html>login</html>")
		default:
			hits++
			http.Error(w, "private", 403)
		}
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined")
	if len(p.search(context.Background(), "example", nil)) != 0 || hits != 0 {
		t.Fatal("redirect followed")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/rest/getCoverArt", nil)
	if err := p.cover(w, r, testVideo); err == nil || strings.Contains(w.Body.String(), "login") {
		t.Fatal("HTML artwork accepted")
	}
}
