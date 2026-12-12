package invidious

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMusicCatalogSearch(t *testing.T) {
	const canonical = `[{"type":"video","videoId":"abcdefghijk","title":"Original title","isListed":false,"author":"Original uploader"},{"type":"channel","authorId":"UCabcdefghijklmnopqrstuv","author":"Artist"},{"type":"video","videoId":"ABCDEFGHIJK","title":"Other video"}]`
	var upstreamCalls, catalogCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(CatalogHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("client headers leaked upstream")
		}
		if r.URL.Path != "/api/v1/search" {
			t.Error("unexpected path")
		}
		if r.URL.Query().Get("q") == "blocked" {
			http.Error(w, "blocked", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(canonical))
	}))
	defer upstream.Close()
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		catalogCalls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get(CatalogHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("client headers leaked to catalog")
		}
		if r.URL.Path != "/v1/search" || r.URL.Query().Get("limit") != "20" {
			t.Error("unexpected sidecar request")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("q") {
		case "outage":
			http.Error(w, "unavailable", 503)
		case "redirect":
			http.Redirect(w, r, "/private", 302)
		case "invalid":
			_, _ = w.Write([]byte(`{"songs":[{"videoId":"bad"}]}`))
		case "oversize":
			_, _ = w.Write([]byte(strings.Repeat("x", catalogBodyLimit+1)))
		default:
			_, _ = w.Write([]byte(`{"songs":[{"videoId":"12345678901","title":"Catalog song","artist":"Catalog artist","artistId":"UCabcdefghijklmnopqrstuv","album":"Catalog album","durationSeconds":185,"artworkUrl":"https://untrusted.test/secret"},{"videoId":"abcdefghijk","title":"Canonical match","artist":"Artist","durationSeconds":210},{"videoId":"12345678901","title":"Duplicate","artist":"A","durationSeconds":185},{"videoId":"bad","title":"Invalid","artist":"A","durationSeconds":1},{"videoId":"00000000000","title":"Invalid duration","artist":"A","durationSeconds":-1},{"videoId":"00000000001","title":"Malformed","artist":"A","durationSeconds":"x"}]}`))
		}
	}))
	defer sidecar.Close()
	f := &fakeAuthorizer{key: "per-user-key", revision: 1}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), CatalogURL: sidecar.URL}, f)
	if err != nil {
		t.Fatal(err)
	}
	call := func(query, key, marker string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/search?"+query, nil)
		r.Header.Set(KeyHeader, key)
		if marker != "" {
			r.Header.Set(CatalogHeader, marker)
		}
		r.Header.Set("Cookie", "secret=1")
		r.Header.Set("Authorization", "secret")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	call("q=music", "wrong", "music", 401)
	f.status = 403
	call("q=music", f.key, "music", 403)
	f.status = 0
	if upstreamCalls.Load() != 0 || catalogCalls.Load() != 0 {
		t.Fatal("unauthorized upstream access")
	}
	ordinary := call("q=music&type=video&page=1", f.key, "", 200).Body.String()
	for _, q := range []string{"q=music&type=video&page=2", "q=music&type=channel", "q=music&type=playlist", "q=music&sort=views", "q=music&date=today", "q=music&q=other", "q=music&duration=short"} {
		if got := call(q, f.key, "music", 200).Body.String(); got != ordinary {
			t.Fatalf("filtered request changed: %s", q)
		}
	}
	if catalogCalls.Load() != 0 {
		t.Fatal("unmarked or filtered request used catalog")
	}
	w := call("q=music&type=video&page=1&region=US", f.key, "music", 200)
	var rows []map[string]any
	if err = json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 4 {
		t.Fatal("bad merge", err, w.Body.String())
	}
	if rows[0]["videoId"] != "12345678901" || rows[0]["title"] != "Catalog song" || rows[0]["authorId"] != "UCabcdefghijklmnopqrstuv" {
		t.Fatal("bad catalog song", rows[0])
	}
	if m, ok := rows[0]["musicMetadata"].(map[string]any); !ok || m["album"] != "Catalog album" {
		t.Fatal("album metadata missing")
	}
	if rows[1]["videoId"] != "abcdefghijk" || rows[1]["isListed"] != false || rows[1]["author"] != "Original uploader" || rows[2]["type"] != "channel" || rows[3]["videoId"] != "ABCDEFGHIJK" {
		t.Fatal("canonical data or ordering lost", rows)
	}
	if strings.Contains(w.Body.String(), "untrusted.test") || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "adaptiveFormats") {
		t.Fatal("unsafe catalog response")
	}
	if catalogCalls.Load() != 1 {
		t.Fatal("unexpected catalog calls")
	}
	for _, q := range []string{"q=outage", "q=redirect", "q=invalid", "q=oversize"} {
		if got := call(q, f.key, "music", 200).Body.String(); got != ordinary {
			t.Fatalf("fallback failed for %s", q)
		}
	}
	before := catalogCalls.Load()
	call("q=blocked", f.key, "music", 502)
	if catalogCalls.Load() != before {
		t.Fatal("catalog bypassed upstream refusal")
	}
}

func TestCatalogConfigAndOptIn(t *testing.T) {
	c, _, err := Load(func(k string) string {
		switch k {
		case "DIRECTFIN_API_INVIDIOUS":
			return "true"
		case "DIRECTFIN_YTMUSIC_API_URL":
			return "http://catalog:8080"
		}
		return ""
	})
	if err != nil || c.CatalogURL != "http://catalog:8080" {
		t.Fatal(c, err)
	}
	for _, raw := range []string{"file:///tmp/x", "http://user:password@host", "http://host/path", "http://host?q=1"} {
		if _, err := newMusicCatalog(raw); err == nil {
			t.Fatal("accepted invalid catalog origin")
		}
	}
	if c, err := newMusicCatalog(""); c != nil || err != nil {
		t.Fatal("optional catalog should be disabled")
	}
	r := httptest.NewRequest("GET", "/api/v1/search?q=abc&type=all", nil)
	r.Header.Add(CatalogHeader, "music")
	r.Header.Add(CatalogHeader, "music")
	if musicSearchRequest(r) {
		t.Fatal("duplicate marker accepted")
	}
	r.Header.Del(CatalogHeader)
	r.Header.Set(CatalogHeader, "music")
	if !musicSearchRequest(r) {
		t.Fatal("music all search not admitted")
	}
}
