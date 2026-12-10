package subsonic

import (
	"directfin/internal/auth"
	"directfin/internal/library"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCatalogRadioSubsonic(t *testing.T) {
	var requests atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/radio" || r.URL.Query().Get("id") != "abcdefghijk" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"songs":[{"videoId":"abcdefghij2","title":"Related","artist":"Artist","album":"Album","durationSeconds":120}]}`)
	}))
	defer up.Close()
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{}})
	a := &Adapter{Store: store, Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin"), Remote: NewRemoteMusic(up.URL, "combined", up.URL)}
	call := func(cmd, pass string) map[string]any {
		r := httptest.NewRequest("GET", "/rest/"+cmd+".view?u=media&p="+pass+"&f=json&v=1.16.1&c=test&id=yt%3Aabcdefghijk&count=1", nil)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		var result map[string]map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err, w.Body.String())
		}
		return result["subsonic-response"]
	}
	if result := call("getSimilarSongs2", "wrong"); result["status"] != "failed" || requests.Load() != 0 {
		t.Fatal("anonymous radio", result)
	}
	for _, v := range []struct{ cmd, key string }{{"getSimilarSongs", "similarSongs"}, {"getSimilarSongs2", "similarSongs2"}} {
		result := call(v.cmd, "pass")
		rows, ok := result[v.key].(map[string]any)
		if !ok || result["status"] != "ok" {
			t.Fatal(result)
		}
		songs, ok := rows["song"].([]any)
		if !ok || len(songs) != 1 || songs[0].(map[string]any)["id"] != "yt:abcdefghij2" {
			t.Fatal(result)
		}
	}
	a.Remote = nil
	before := requests.Load()
	result := call("getSimilarSongs2", "pass")
	if result["status"] != "ok" || requests.Load() != before {
		t.Fatal("disabled radio", result)
	}
}
