package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// This fake checks route construction. Persistence and isolation are tested
// against the real storage engines by the identity contract tests.
type watchLaterFake struct {
	historyFake
	entries []invidiousaccount.Entry
}

func (f *watchLaterFake) Playlists(_ context.Context, _ GrantSubject, c invidiousaccount.PlaylistChange, local bool) ([]invidiousaccount.Playlist, int) {
	if !c.WatchLater || !c.Valid() || local {
		return nil, 400
	}
	switch c.Op {
	case "add":
		for _, e := range f.entries {
			if e.VideoID == c.Entry.VideoID {
				return nil, 0
			}
		}
		f.entries = append(f.entries, c.Entry)
	case "remove":
		for i, e := range f.entries {
			if e.VideoID == c.VideoID {
				f.entries = append(f.entries[:i], f.entries[i+1:]...)
				break
			}
		}
	}
	return []invidiousaccount.Playlist{{ID: invidiousaccount.WatchLaterID, Title: "Watch Later", Updated: 1, Entries: f.entries}}, 0
}

func TestWatchLaterRoutes(t *testing.T) {
	const id = "abcdefghijk"
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/api/v1/videos/"+id || r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected upstream request")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"videoId": id, "title": "Remote video", "author": "Author", "authorId": "UCabcdefghijklmnopqrstuv", "lengthSeconds": 120, "isListed": true})
	}))
	defer upstream.Close()
	auth := &fakeAuthorizer{key: "private-key", revision: 1}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	f := &watchLaterFake{}
	if err = a.EnableHistory(f); err != nil {
		t.Fatal(err)
	}
	cookie := ""
	req := func(method, path, key, origin, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if path == "/login?type=invidious" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	req("GET", watchLaterRoot, auth.key, "", "", 401)
	login := req("POST", "/login?type=invidious", auth.key, "", "email=directfin&password=private-key", 302)
	cookie = "SID=" + login.Result().Cookies()[0].Value
	req("GET", watchLaterRoot, "", "", "", 401)
	assertCount := func(want int) {
		t.Helper()
		w := req("GET", watchLaterRoot, auth.key, "", "", 200)
		var row struct {
			Count  int               `json:"videoCount"`
			Videos []json.RawMessage `json:"videos"`
		}
		if json.Unmarshal(w.Body.Bytes(), &row) != nil || row.Count != want || row.Videos == nil || len(row.Videos) != want {
			t.Fatal(w.Body.String())
		}
	}
	assertCount(0)
	req("PUT", watchLaterRoot+"/"+id, auth.key, "https://evil.example", "", 403)
	req("PUT", watchLaterRoot+"/df12345678B", auth.key, "", "", 400)
	req("PUT", watchLaterRoot+"/"+id+"?local=true", auth.key, "", "", 400)
	req("PUT", watchLaterRoot+"/"+id, auth.key, "", "bad body", 400)
	req("DELETE", watchLaterRoot, auth.key, "", "", 405)
	if calls.Load() != 0 {
		t.Fatal("invalid request contacted upstream")
	}
	req("PUT", watchLaterRoot+"/"+id, auth.key, "", "", 204)
	req("PUT", watchLaterRoot+"/"+id, auth.key, "", "", 204)
	assertCount(1)
	req("DELETE", watchLaterRoot+"/"+id, auth.key, "", "", 204)
	req("DELETE", watchLaterRoot+"/"+id, auth.key, "", "", 204)
	assertCount(0)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	auth.revision++
	req("GET", watchLaterRoot, auth.key, "", "", 401)
}
