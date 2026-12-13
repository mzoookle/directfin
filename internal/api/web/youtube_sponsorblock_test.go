package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSponsorBlockProxy(t *testing.T) {
	id := "abcdefghijk"
	hash := sha256.Sum256([]byte(id))
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/private/api/skipSegments/"+hex.EncodeToString(hash[:2]) || r.URL.Query().Get("videoID") != "" || r.URL.Query().Get("service") != "YouTube" || r.URL.Query().Get("actionTypes") != `["skip"]` || !strings.Contains(r.URL.Query().Get("categories"), "music_offtopic") || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected upstream request: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{"videoID":"otherid1234","segments":[{"segment":[1,2],"category":"sponsor","actionType":"skip"}]},{"videoID":"abcdefghijk","segments":[{"segment":[10,15],"category":"music_offtopic","actionType":"skip","videoDuration":100},{"segment":[1,5],"category":"sponsor","actionType":"skip"},{"segment":[1,5],"category":"sponsor","actionType":"skip"},{"segment":[20,25],"category":"sponsor","actionType":"mute"},{"segment":[-1,2],"category":"intro","actionType":"skip"},{"segment":[2,1],"category":"intro","actionType":"skip"},{"segment":[1,2],"category":"unknown","actionType":"skip"}]}]`)
	}))
	defer server.Close()
	c, err := newSponsorBlock(server.URL + "/private/")
	if err != nil {
		t.Fatal(err)
	}
	rows, status := c.segments(context.Background(), id)
	if status != 200 || len(rows) != 2 || rows[0].Start != 1 || rows[1].Category != "music_offtopic" || rows[1].Duration != 100 {
		t.Fatalf("%d %+v", status, rows)
	}
	for _, bad := range []string{"../foo", "df12345678B", "short"} {
		if _, status := c.segments(context.Background(), bad); status != 400 {
			t.Fatal(status)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
func TestSponsorBlockRefusals(t *testing.T) {
	for _, bad := range []string{"ftp://example.com", "https://user:pass@example.com", "https://example.com/?q=x", "https://example.com/#fragment", "https://example.com/a/../b", "https://example.com/a%2fb"} {
		if _, err := newSponsorBlock(bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if c, e := newSponsorBlock(""); c != nil || e != nil {
		t.Fatal(c, e)
	}
	for _, tc := range []struct {
		code, want int
		body       string
	}{{404, 200, ""}, {429, 429, ""}, {302, 502, ""}, {200, 502, "null"}, {200, 502, strings.Repeat("x", sponsorBlockMaxBody+1)}, {200, 200, `[]`}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Location", "http://127.0.0.1:1/unsafe")
			w.WriteHeader(tc.code)
			fmt.Fprint(w, tc.body)
		}))
		c, e := newSponsorBlock(srv.URL)
		if e != nil {
			t.Fatal(e)
		}
		rows, status := c.segments(context.Background(), "abcdefghijk")
		srv.Close()
		if status != tc.want || (status == 200 && (rows == nil || len(rows) != 0)) {
			t.Fatalf("%d => %d %+v", tc.code, status, rows)
		}
	}
}
