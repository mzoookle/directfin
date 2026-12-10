package subsonic

import (
	"directfin/internal/auth"
	"directfin/internal/library"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLyricsSubsonicWire(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/lyrics" || r.URL.Query().Get("id") != "abcdefghijk" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"synced":true,"lines":[{"start":0,"value":"Original & safe"},{"start":5000,"value":"Second"}],"source":"Test"}`)
	}))
	defer up.Close()
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{}})
	a := &Adapter{Store: store, Credentials: auth.New("media", "pass", strings.Repeat("x", 32), "directfin"), Remote: NewRemoteMusic(up.URL, "combined", up.URL)}
	call := func(command, format, password string) string {
		r := httptest.NewRequest("GET", "/rest/"+command+".view?u=media&p="+password+"&v=1.16.1&c=test&f="+format+"&id=yt%3Aabcdefghijk", nil)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w.Body.String()
	}
	body := call("getLyricsBySongId", "json", "pass")
	var resp struct {
		Response struct {
			Status     string
			LyricsList struct {
				StructuredLyrics []struct {
					Synced bool
					Line   []LyricLine
				}
			}
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	l := resp.Response.LyricsList.StructuredLyrics
	if resp.Response.Status != "ok" || len(l) != 1 || !l[0].Synced || len(l[0].Line) != 2 || l[0].Line[0].Start == nil || *l[0].Line[0].Start != 0 {
		t.Fatal(body)
	}
	if body := call("getLyricsBySongId", "xml", "pass"); !strings.Contains(body, `<line start="0">Original &amp; safe</line>`) {
		t.Fatal(body)
	}
	if body := call("getLyricsBySongId", "json", "wrong"); !strings.Contains(body, `"status":"failed"`) || strings.Contains(body, "Original") {
		t.Fatal(body)
	}
	if body := call("getOpenSubsonicExtensions", "json", "pass"); !strings.Contains(body, `"versions":[1]`) || !strings.Contains(body, `"songLyrics"`) {
		t.Fatal(body)
	}
}
