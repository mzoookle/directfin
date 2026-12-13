package invidious

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type webBrowseAuth struct{}

func (webBrowseAuth) Authorize(context.Context, string) (GrantSubject, int) {
	return GrantSubject{}, 401
}
func (webBrowseAuth) Validate(context.Context, GrantSubject) int { return 401 }

func TestWebBrowseRemoteOnly(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credential leaked")
		}
		switch r.URL.Path {
		case "/api/v1/search":
			if r.URL.Query().Get("q") != "a & b" || r.URL.Query().Get("type") != "video" || r.URL.Query().Get("page") != "2" {
				t.Error("unexpected search query")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"type":"video","videoId":"abcdefghijk","title":"<script>example</script>","author":"Example","url":"https://private.example/video"},{"type":"video","videoId":"abcdefghijk","title":"Duplicate"},{"type":"video","videoId":"df12345678B","title":"Reserved"},{"type":"video","videoId":"12345678901","title":"Unlisted","isListed":false},{"type":"channel","videoId":"12345678902","title":"Channel"}]`))
		case "/vi/abcdefghijk/mqdefault.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xe0})
		case "/vi/12345678903/mqdefault.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("<html>not an image</html>"))
		case "/vi/12345678904/mqdefault.jpg":
			http.Redirect(w, r, "/private", 302)
		default:
			t.Error("unexpected upstream path")
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	a, err := NewMultiuser(Config{Upstream: upstream.URL, AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), PublicURL: "https://directfin.example"}, webBrowseAuth{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rows, status := a.WebSearch(ctx, "a & b", 2)
	if status != 200 || len(rows) != 1 || rows[0].ID != "abcdefghijk" {
		t.Fatalf("unexpected rows/status: %v %d", rows, status)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "private.example") {
		t.Fatal("upstream URL leaked")
	}
	for _, term := range []string{"", strings.Repeat("x", 201), "bad\x00term"} {
		if _, status = a.WebSearch(ctx, term, 1); status != 400 {
			t.Fatalf("invalid search status %d", status)
		}
	}
	if _, status = a.WebSearch(ctx, "valid", 101); status != 400 {
		t.Fatal(status)
	}
	for _, id := range []string{"../private", "df12345678B", "https://example"} {
		if _, _, status = a.WebThumbnail(ctx, id); status != 404 {
			t.Fatal(status)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("invalid requests reached upstream")
	}
	if _, typ, status := a.WebThumbnail(ctx, "abcdefghijk"); status != 200 || typ != "image/jpeg" {
		t.Fatalf("image %s %d", typ, status)
	}
	for _, id := range []string{"12345678903", "12345678904"} {
		if _, _, status = a.WebThumbnail(ctx, id); status != 502 {
			t.Fatal(status)
		}
	}
	for i := 0; i < cap(a.slots); i++ {
		a.slots <- struct{}{}
	}
	if _, status = a.WebSearch(ctx, "valid", 1); status != 503 {
		t.Fatal(status)
	}
	for len(a.slots) > 0 {
		<-a.slots
	}
	if calls.Load() != 4 {
		t.Fatal("unexpected request count")
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/search?q=a", nil))
	if w.Code != 401 {
		t.Fatal("external API authentication changed")
	}
}
