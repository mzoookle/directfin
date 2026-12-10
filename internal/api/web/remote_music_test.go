package web

import (
	"directfin/internal/api/subsonic"
	"directfin/internal/auth"
	"directfin/internal/library"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRemoteMusicWeb(t *testing.T) {
	const id = "yt:abcdefghijk"
	var searches atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("leaked credentials")
		}
		switch r.URL.Path {
		case "/api/v1/search":
			searches.Add(1)
			fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghij2","title":"Artist - Existing (Official Audio)","author":"Artist - Topic","lengthSeconds":120},{"type":"video","videoId":"abcdefghijk","title":"Remote <song>","author":"Artist","lengthSeconds":123}]`)
		case "/api/v1/videos/abcdefghijk":
			fmt.Fprint(w, `{"videoId":"abcdefghijk","title":"Remote <song>","author":"Artist","lengthSeconds":123,"adaptiveFormats":[{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/videoplayback?sig=private","bitrate":"128000"}]}`)
		case "/videoplayback":
			if r.Header.Get("Range") != "bytes=0-3" {
				t.Error("range not forwarded")
			}
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Content-Range", "bytes 0-3/10")
			w.WriteHeader(206)
			fmt.Fprint(w, "abcd")
		case "/vi/abcdefghijk/mqdefault.jpg":
			w.Write([]byte{0xff, 0xd8, 0xff, 0xdb, 0x00, 0x43})
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	local := &library.Track{ID: "local", Title: "Existing", Artist: "Artist", Path: "song.flac"}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{"local": local}}})
	a := &Adapter{Store: store, Music: true, Cast: true, CastBase: "http://192.168.1.20:8096", Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin"), Remote: subsonic.NewRemoteMusic(up.URL, "combined")}
	call := func(path string, login bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if login {
			r.SetBasicAuth("media", "pass")
		}
		r.Header.Set("Range", "bytes=0-3")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if w := call("/browse/music?q=Artist", false); w.Code != 401 || searches.Load() != 0 {
		t.Fatal("anonymous search", w.Code, searches.Load())
	}
	var signed string
	for _, path := range []string{"/browse/music?q=Artist", "/browse/?q=Artist&scope=music", "/browse/?q=Artist"} {
		w := call(path, true)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Invidious stream") || !strings.Contains(body, "local file") || strings.Contains(body, "abcdefghij2") || strings.Contains(body, "Remote <song>") || strings.Contains(body, "sig=private") || !strings.Contains(body, "/browse/cast?track=yt%3Aabcdefghijk") {
			t.Fatal(w.Code, body)
		}
		if strings.Index(body, "Existing") >= strings.Index(body, "Remote &lt;song&gt;") || !strings.Contains(body, "Remote &lt;song&gt;") {
			t.Fatal("local ordering or escaping", body)
		}
		match := regexp.MustCompile(`href="(/browse/audio/yt:abcdefghijk\?grant=[^"]+)"`).FindStringSubmatch(body)
		if len(match) != 2 {
			t.Fatal("missing signed link", body)
		}
		signed = html.UnescapeString(match[1])
	}
	if w := call("/browse/cast?track="+id, false); w.Code != 401 {
		t.Fatal("anonymous cast controller", w.Code)
	}
	cast := call("/browse/cast?track="+id, true)
	body := cast.Body.String()
	if cast.Code != 200 || !strings.Contains(body, "Remote &lt;song&gt;") || !strings.Contains(body, `data-type="audio/mp4"`) || !strings.Contains(body, `data-artist="Artist"`) || strings.Contains(body, "sig=private") {
		t.Fatal("remote cast controller", cast.Code, body)
	}
	castURL := func(attr string) string {
		t.Helper()
		match := regexp.MustCompile(attr + `="([^"]+)"`).FindStringSubmatch(body)
		if len(match) != 2 || !strings.HasPrefix(match[1], a.CastBase+"/browse/") {
			t.Fatal("missing signed receiver URL", attr)
		}
		return strings.TrimPrefix(html.UnescapeString(match[1]), a.CastBase)
	}
	media, art := castURL("data-url"), castURL("data-art")
	if w := call(media, false); w.Code != 206 || w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Body.String() != "abcd" {
		t.Fatal("receiver audio", w.Code, w.Body.String())
	}
	if w := call(art, false); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("receiver artwork", w.Code)
	}
	for _, path := range []string{"/browse/cast-art/" + id, strings.Replace(art, id, "yt:abcdefghij9", 1), strings.Replace(media, "/browse/audio/", "/browse/cast-art/", 1)} {
		if w := call(path, false); w.Code != 401 {
			t.Fatal("invalid artwork grant", w.Code)
		}
	}
	a.Cast = false
	if w := call("/browse/cast?track="+id, true); w.Code != 404 {
		t.Fatal("disabled cast controller", w.Code)
	}
	a.Cast = true
	if w := call(signed, false); w.Code != 206 || w.Body.String() != "abcd" || w.Header().Get("Content-Range") != "bytes 0-3/10" {
		t.Fatal("remote stream", w.Code, w.Body.String())
	}
	if w := call("/browse/audio/"+id, false); w.Code != 401 {
		t.Fatal("unsigned audio", w.Code)
	}
	if w := call(strings.Replace(signed, id, "yt:abcdefghij9", 1), false); w.Code != 401 {
		t.Fatal("cross-track grant", w.Code)
	}
	if w := call("/browse/music-art/"+id, false); w.Code != 401 {
		t.Fatal("anonymous artwork", w.Code)
	}
	if w := call("/browse/music-art/"+id, true); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("remote artwork", w.Code)
	}
	before := searches.Load()
	if w := call("/browse/?q=Artist&scope=video", true); w.Code != 200 || searches.Load() != before {
		t.Fatal("video search called provider", w.Code, searches.Load())
	}
	a.Remote = subsonic.NewRemoteMusic(up.URL, "fallback")
	if w := call("/browse/music?q=Artist", true); w.Code != 200 || searches.Load() != before || strings.Contains(w.Body.String(), "Invidious stream") {
		t.Fatal("fallback", w.Code)
	}
	a.Remote = nil
	if w := call("/browse/cast?track="+id, true); w.Code != 404 {
		t.Fatal("disabled remote cast", w.Code)
	}
	if w := call(art, false); w.Code != 404 {
		t.Fatal("disabled remote cast artwork", w.Code)
	}
	if w := call(signed, false); w.Code != 404 {
		t.Fatal("disabled stream", w.Code)
	}
	if w := call("/browse/music?q=Artist", true); w.Code != 200 || searches.Load() != before || strings.Contains(w.Body.String(), "Invidious stream") {
		t.Fatal("disabled search", w.Code)
	}
}
