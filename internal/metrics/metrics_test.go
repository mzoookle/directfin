package metrics_test

import (
	"context"
	"directfin/internal/api/jellyfin"
	"directfin/internal/auth"
	"directfin/internal/library"
	"directfin/internal/metrics"
	"directfin/internal/scanner"
	"directfin/internal/streaming"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOperations(t *testing.T) {
	store := &library.Store{}
	s := &metrics.Monitor{Store: store, Handler: &jellyfin.Adapter{Store: store, Credentials: auth.Credentials{Token: "token"}}, Classify: jellyfin.RouteFamily}
	s.MetricsToken = strings.Repeat("a", 32)
	check := func(path, auth string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d want %d", path, w.Code, want)
		}
		return w
	}
	check("/healthz", "", 200)
	check("/readyz", "", 503)
	check("/metrics", "", 401)
	check("/Items", "Bearer token", 503)
	store.Store(&library.Index{Items: map[string]*library.Item{"x": {Type: "Episode"}}})
	check("/readyz", "", 200)
	w := check("/metrics", "Bearer "+s.MetricsToken, 200)
	if !strings.Contains(w.Body.String(), `directfin_library_items{type="Episode"} 1`) || !strings.Contains(w.Body.String(), "directfin_http_requests_total 1") {
		t.Fatal(w.Body.String())
	}
	for _, name := range []string{"go_heap_alloc_bytes", "go_heap_live_bytes", "go_heap_released_bytes", "go_memory_sys_bytes", "go_gc_cycles_total", "go_goroutines", "music_scan_cache_hits", "last_video_scan_duration_seconds"} {
		if !strings.Contains(w.Body.String(), "directfin_"+name+" ") {
			t.Fatal("missing metric", name)
		}
	}
	s.Draining.Store(true)
	check("/readyz", "", 503)
	check("/Items", "Bearer token", 503)
	check("/healthz", "", 200)
	s.MetricsToken = ""
	check("/metrics", "", 404)
}
func TestLoginLimit(t *testing.T) {
	s := &auth.Limiter{}
	for i := 0; i < 20; i++ {
		if !s.Allow() {
			t.Fatal(i)
		}
	}
	if s.Allow() {
		t.Fatal("limit bypassed")
	}
	if (auth.Credentials{}).ValidToken("") {
		t.Fatal("empty token accepted")
	}
}
func TestSafeOpen(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside")
	dir := filepath.Join(root, "media")
	os.Mkdir(outside, 0700)
	os.Mkdir(dir, 0700)
	os.WriteFile(filepath.Join(outside, "secret.mkv"), []byte("secret"), 0600)
	p := filepath.Join(dir, "video.mkv")
	os.WriteFile(p, []byte("video"), 0600)
	f, e := streaming.OpenRegular(p)
	if e != nil {
		t.Fatal(e)
	}
	f.Close()
	os.Remove(p)
	os.Symlink(filepath.Join(outside, "secret.mkv"), p)
	if f, e = streaming.OpenRegular(p); e == nil {
		f.Close()
		t.Fatal("file symlink followed")
	}
	os.RemoveAll(dir)
	os.Symlink(outside, dir)
	if f, e = streaming.OpenRegular(filepath.Join(dir, "secret.mkv")); e == nil {
		f.Close()
		t.Fatal("directory symlink followed")
	}
}
func TestCancelledScan(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d := t.TempDir()
	if _, e := scanner.ScanContext(ctx, d, d); e == nil {
		t.Fatal("scan not cancelled")
	}
}
