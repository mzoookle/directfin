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

func TestDirectfinSponsorBlockRoute(t *testing.T) {
	var calls atomic.Int32
	sb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || !strings.HasPrefix(r.URL.Path, "/api/skipSegments/") {
			t.Error("unexpected upstream request")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{"videoID":"abcdefghijk","segments":[{"segment":[1,5],"category":"sponsor","actionType":"skip","videoDuration":120},{"segment":[5,6],"category":"music_offtopic","actionType":"skip"}]},{"videoID":"otherid1234","segments":[{"segment":[8,9],"category":"sponsor","actionType":"skip"}]}]`)
	}))
	defer sb.Close()
	t.Setenv("DIRECTFIN_YOUTUBE_SPONSORBLOCK_URL", sb.URL)
	auth := &fakeAuthorizer{key: "private-key", revision: 1}
	a, err := NewMultiuser(Config{Upstream: sb.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	path := sponsorBlockPath + "abcdefghijk"
	req := func(method, path, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		r.Header.Set("Cookie", "SID=ignored")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	req("GET", path, "", 401)
	req("GET", path, "bad-key", 401)
	req("POST", path, auth.key, 405)
	req("GET", path+"?url=https://evil.example", auth.key, 400)
	req("GET", sponsorBlockPath+"df12345678B", auth.key, 400)
	if calls.Load() != 0 {
		t.Fatal("invalid request contacted upstream")
	}
	w := req("GET", path, auth.key, 200)
	var rows []struct {
		VideoID  string `json:"videoID"`
		Segments []struct {
			Category   string `json:"category"`
			ActionType string `json:"actionType"`
		} `json:"segments"`
	}
	if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].VideoID != "abcdefghijk" || len(rows[0].Segments) != 2 || rows[0].Segments[1].Category != "music_offtopic" || rows[0].Segments[1].ActionType != "skip" {
		t.Fatal(w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" || calls.Load() != 1 {
		t.Fatal("unexpected cache or upstream behavior")
	}
	auth.status = 403
	req("GET", path, auth.key, 403)
	auth.status = 0
	a.sponsorBlock = nil
	req("GET", path, auth.key, 404)
	if calls.Load() != 1 {
		t.Fatal("disabled provider contacted upstream")
	}
}
