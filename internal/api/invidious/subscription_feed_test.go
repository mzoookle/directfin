package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubscriptionFeed(t *testing.T) {
	const good = "UCabcdefghijklmnopqrstuv"
	const bad = "UCABCDEFGHIJKLMNOPQRSTUV"
	const video = "abcdefghijk"
	const older = "lmnopqrstuv"
	var requests atomic.Int32
	var outage atomic.Bool
	now := time.Now().Unix() - 60
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.URL.Query().Get("sort_by") != "newest" {
			t.Error("unexpected upstream credentials or request")
		}
		if r.URL.Path == "/api/v1/channels/"+bad+"/videos" || outage.Load() {
			http.Error(w, "outage", 502)
			return
		}
		if r.URL.Path != "/api/v1/channels/"+good+"/videos" {
			t.Errorf("unexpected upstream route %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		row := func(id, authorID string, when int64) map[string]any {
			return map[string]any{"videoId": id, "authorId": authorID, "author": "Remote artist", "title": "Remote song", "published": when, "lengthSeconds": 120, "isListed": true, "adaptiveFormats": []any{"secret"}, "videoThumbnails": []any{map[string]any{"url": "https://evil.example/private"}}}
		}
		private := row("ABCDEFGHIJK", good, now+1)
		private["isListed"] = false
		restricted := row("ZYXWVUTSRQP", good, now+2)
		restricted["visibility"] = "unlisted"
		_ = json.NewEncoder(w).Encode(map[string]any{"videos": []any{row(older, good, now-120), row(video, good, now), row(video, good, now), row(LocalTrackID("one"), good, now), row("12345678901", bad, now), private, restricted}})
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "private-key", revision: 1}}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	artist := &library.Artist{ID: "artist", Name: "Local artist"}
	track := &library.Track{ID: "one", ArtistID: artist.ID, Title: "Local song", Artist: artist.Name, Path: "/private/one.flac", Size: 100, Duration: 120, Modified: (now - 60) * int64(time.Second)}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Artists: map[string]*library.Artist{artist.ID: artist}, Tracks: map[string]*library.Track{track.ID: track}}})
	if err = a.EnableLocalMusic(store); err != nil {
		t.Fatal(err)
	}
	local := invidiousaccount.Subscription{Author: artist.Name, AuthorID: LocalArtistID(artist.ID)}
	remote := invidiousaccount.Subscription{Author: "Remote artist", AuthorID: good}
	unavailable := invidiousaccount.Subscription{Author: "Unavailable", AuthorID: bad}
	f := &subscriptionFake{rows: []invidiousaccount.Subscription{remote, local, unavailable}}
	if err = a.EnableHistory(f); err != nil {
		t.Fatal(err)
	}
	subject, _ := auth.Authorize(context.Background(), auth.key)
	token, err := a.sealHistorySession(subject)
	if err != nil {
		t.Fatal(err)
	}
	cookie := "SID=" + token
	req := func(method, path, mode, key, sid string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set(KeyHeader, key)
		if sid != "" {
			r.Header.Set("Cookie", sid)
		}
		if mode != "" {
			r.Header.Set(CatalogHeader, "music")
			r.Header.Set(MusicSourceHeader, mode)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	root := "/api/v1/auth/feed"
	read := func(w *httptest.ResponseRecorder, want ...string) {
		t.Helper()
		var obj struct {
			Videos []struct {
				ID string `json:"videoId"`
			} `json:"videos"`
			Notifications []any `json:"notifications"`
		}
		if json.Unmarshal(w.Body.Bytes(), &obj) != nil || obj.Notifications == nil || len(obj.Notifications) != 0 || obj.Videos == nil || len(obj.Videos) != len(want) {
			t.Fatalf("unexpected feed: %s", w.Body.String())
		}
		for i, id := range want {
			if obj.Videos[i].ID != id {
				t.Fatalf("order: %s", w.Body.String())
			}
		}
		if strings.Contains(w.Body.String(), "/private/") || strings.Contains(w.Body.String(), "evil.example") || strings.Contains(w.Body.String(), "adaptiveFormats") {
			t.Fatal("unsafe field")
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("cache control")
		}
	}
	req("GET", root, "", auth.key, "", 401)
	req("GET", root, "", "", cookie, 401)
	req("POST", root, "", auth.key, cookie, 405)
	req("GET", root+"?page=0", "", auth.key, cookie, 400)
	req("GET", root+"?max_results=201", "", auth.key, cookie, 400)
	req("GET", root+"?page=1&page=2", "", auth.key, cookie, 400)
	read(req("GET", root, "local", auth.key, cookie, 200), LocalTrackID(track.ID))
	if requests.Load() != 0 {
		t.Fatal("local made upstream request")
	}
	w := req("GET", root+"?local=true", "combined", auth.key, cookie, 200)
	read(w, video, LocalTrackID(track.ID), older)
	if w.Header().Get("X-Directfin-Feed-Partial") != "true" || requests.Load() != 2 {
		t.Fatal("partial/calls")
	}
	if a.metrics.partialFeeds.Load() != 1 {
		t.Fatal("partial feed metric missing")
	}
	read(req("GET", root+"?max_results=1&page=2", "combined", auth.key, cookie, 200), LocalTrackID(track.ID))
	read(req("GET", root, "remote", auth.key, cookie, 200), video, older)
	if requests.Load() != 2 {
		t.Fatal("cache miss")
	}
	auth.localStatus = 403
	read(req("GET", root, "combined", auth.key, cookie, 200), video, older)
	auth.localStatus = 0
	// Only a current subscription can use cached public rows.
	f.rows = []invidiousaccount.Subscription{local}
	read(req("GET", root, "combined", auth.key, cookie, 200), LocalTrackID(track.ID))
	f.rows = []invidiousaccount.Subscription{}
	read(req("GET", root, "combined", auth.key, cookie, 200))
	// Invalidate cache and verify a total outage is not an empty success.
	a.feed.mu.Lock()
	a.feed.cache = nil
	a.feed.mu.Unlock()
	outage.Store(true)
	f.rows = []invidiousaccount.Subscription{remote}
	req("GET", root, "combined", auth.key, cookie, 503)
	f.rows = append(f.rows, local)
	read(req("GET", root, "combined", auth.key, cookie, 200), LocalTrackID(track.ID))
	auth.revision++
	req("GET", root, "", auth.key, cookie, 401)
}

func TestFeedCacheBoundsAndCooldown(t *testing.T) {
	f := &subscriptionFeed{}
	for i := 0; i < feedCacheLimit+1; i++ {
		f.remember(string(rune(i+100)), nil, 0)
	}
	if len(f.cache) != feedCacheLimit {
		t.Fatal("cache cap")
	}
	f.remember("failed", nil, 502)
	v, ok := f.cached("failed", time.Now())
	if !ok || v.status != 502 || v.rows != nil {
		t.Fatal("failure marker")
	}
	if _, ok = f.cached("failed", time.Now().Add(time.Minute)); ok {
		t.Fatal("expired cache")
	}
	f.backoff("60")
	if n := f.retryDelay(); n < 59 || n > 60 {
		t.Fatalf("cooldown: %d", n)
	}
	f.backoff("1")
	if f.retryDelay() < 59 {
		t.Fatal("shortened cooldown")
	}
}

type feedRecheckBackend struct {
	historyFake
	rows         []invidiousaccount.Subscription
	reads        int
	secondStatus int
}

func (f *feedRecheckBackend) Subscriptions(_ context.Context, _ GrantSubject, _ string, _ invidiousaccount.Subscription, _ bool) ([]invidiousaccount.Subscription, int) {
	f.reads++
	if f.reads == 1 {
		return f.rows, 0
	}
	return nil, f.secondStatus
}

func TestFeedRechecksAndUpstreamCooldown(t *testing.T) {
	const id = "UCabcdefghijklmnopqrstuv"
	var calls atomic.Int32
	var rate atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if rate.Load() {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"videos": []any{map[string]any{"videoId": "abcdefghijk", "authorId": id, "author": "Artist", "title": "Song", "published": time.Now().Add(-time.Minute).Format(time.RFC3339), "lengthSeconds": 120}}})
	}))
	defer upstream.Close()
	auth := &fakeAuthorizer{key: "private-key", revision: 1}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	f := &feedRecheckBackend{rows: []invidiousaccount.Subscription{{Author: "Artist", AuthorID: id}}}
	if err = a.EnableHistory(f); err != nil {
		t.Fatal(err)
	}
	subject, _ := auth.Authorize(context.Background(), auth.key)
	token, err := a.sealHistorySession(subject)
	if err != nil {
		t.Fatal(err)
	}
	req := func(want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/auth/feed", nil)
		r.Header.Set(KeyHeader, auth.key)
		r.Header.Set("Cookie", "SID="+token)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	// The subscription disappeared while fetching; the cached public response
	// must not be returned for this account after the final membership check.
	w := req(200)
	if strings.Contains(w.Body.String(), "abcdefghijk") || f.reads != 2 || calls.Load() != 1 {
		t.Fatal(w.Body.String())
	}
	f.reads = 0
	f.secondStatus = 401
	req(401)
	if calls.Load() != 1 {
		t.Fatal("cache not reused")
	}
	a.feed.mu.Lock()
	a.feed.cache = nil
	a.feed.mu.Unlock()
	rate.Store(true)
	f.reads = 0
	f.secondStatus = 0
	w = req(429)
	if w.Header().Get("Retry-After") != "60" || calls.Load() != 2 {
		t.Fatal("rate limit not honored")
	}
	f.reads = 0
	req(429)
	if calls.Load() != 2 {
		t.Fatal("retried during upstream cooldown")
	}
}
