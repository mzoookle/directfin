package web

import (
	"directfin/internal/api/subsonic"
	"directfin/internal/auth"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCatalogRadioWeb(t *testing.T) {
	var requests atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/radio" || r.URL.Query().Get("id") != "abcdefghijk" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghijk","title":"Seed","artist":"Artist","album":"Album","durationSeconds":120},{"videoId":"abcdefghij2","title":"Zulu","artist":"Artist","album":"Album","durationSeconds":150},{"videoId":"abcdefghij3","title":"Alpha","artist":"Artist","album":"Album","durationSeconds":160}]}`)
	}))
	defer up.Close()
	store := &library.Store{}
	local := &library.Track{ID: "local", Title: "Alpha", Artist: "Artist", Album: "Album", Duration: 160, Path: "local.flac"}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{"local": local}}})
	a := &Adapter{Store: store, Music: true, Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin"), Remote: subsonic.NewRemoteMusic(up.URL, "combined", up.URL)}
	call := func(path string, login bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if login {
			r.SetBasicAuth("media", "pass")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	const path = "/browse/music?id=yt%3Aabcdefghijk&kind=radio"
	if w := call(path, false); w.Code != 401 || requests.Load() != 0 {
		t.Fatal("anonymous radio", w.Code, requests.Load())
	}
	if w := call("/browse/music?kind=tracks", true); w.Code != 200 || !strings.Contains(w.Body.String(), ">Radio</a>") {
		t.Fatal("missing local radio link", w.Code, w.Body.String())
	}
	w := call(path, true)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `id="queue-radio"`) || !strings.Contains(body, "Start radio") || !strings.Contains(body, "YouTube Music catalog") || !strings.Contains(body, "local file") || strings.Index(body, "Zulu") < 0 || strings.Index(body, "Alpha") < 0 || strings.Index(body, "Zulu") >= strings.Index(body, "Alpha") || strings.Contains(body, "Seed — Artist") {
		t.Fatal("radio output", w.Code, body)
	}
	if !strings.Contains(body, "/browse/audio/yt:abcdefghij2?grant=") || !strings.Contains(body, "/browse/audio/local?grant=") {
		t.Fatal("missing signed audio", body)
	}
	a.Remote = nil
	before := requests.Load()
	if w := call(path, true); w.Code != 404 || requests.Load() != before {
		t.Fatal("disabled radio", w.Code)
	}
	if w := call("/browse/music?kind=tracks", true); strings.Contains(w.Body.String(), ">Radio</a>") {
		t.Fatal("disabled radio link")
	}
}
