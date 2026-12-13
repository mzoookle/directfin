package invidious

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *deadlineRecorder) SetWriteDeadline(d time.Time) error { w.deadline = d; return nil }
func TestAdapterMetricsAndDeadlines(t *testing.T) {
	a, err := New(Config{Upstream: "http://example.invalid", PublicURL: "https://directfin.example", Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	request := func(path, key string, w http.ResponseWriter) {
		r := httptest.NewRequest("GET", path, nil)
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		a.ServeHTTP(w, r)
	}
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now()
	request("/api/v1/stats", testKey, w)
	if w.Code != 200 || w.deadline.Before(start.Add(nonMediaWriteTimeout)) || w.deadline.After(time.Now().Add(nonMediaWriteTimeout)) {
		t.Fatalf("stats deadline/status: %v %d", w.deadline, w.Code)
	}
	media := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	request("/videoplayback?df=private-grant", testKey, media)
	if !media.deadline.IsZero() || media.Code != 401 {
		t.Fatalf("media deadline/status: %v %d", media.deadline, media.Code)
	}
	request("/api/v1/search?q=private-query", "", httptest.NewRecorder())
	request("/api/v1/auth/playlists/IVPLdfprivate-id", testKey, httptest.NewRecorder())
	request("/private-path", testKey, httptest.NewRecorder())
	for i := 0; i < cap(a.slots); i++ {
		a.slots <- struct{}{}
	}
	request("/api/v1/popular", testKey, httptest.NewRecorder())
	var b bytes.Buffer
	a.WriteMetrics(&b)
	for _, want := range []string{
		`directfin_invidious_requests_total{family="metadata",outcome="2xx"} 1`,
		`directfin_invidious_requests_total{family="metadata",outcome="503"} 1`,
		`directfin_invidious_requests_total{family="media",outcome="4xx"} 1`,
		`directfin_invidious_requests_total{family="search",outcome="4xx"} 1`,
		`directfin_invidious_requests_total{family="account",outcome="4xx"} 1`,
		`directfin_invidious_requests_total{family="other",outcome="4xx"} 1`,
		`directfin_invidious_active_requests{family="metadata"} 0`,
		`directfin_invidious_request_duration_seconds_count{family="metadata"} 2`,
		`directfin_invidious_limiter_in_use{pool="upstream"} 8`,
		`directfin_invidious_limiter_capacity{pool="media"} 8`,
	} {
		if !strings.Contains(b.String(), want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	for _, secret := range []string{testKey, "private-grant", "private-query", "IVPLdfprivate-id", "private-path", "example.invalid", "directfin.example"} {
		if strings.Contains(b.String(), secret) {
			t.Fatal("private data in metrics")
		}
	}
	if a.metrics.families[6].bytes.Load() < int64(w.Body.Len()) {
		t.Fatal("response bytes missing")
	}
}

func TestAdapterMetricsConcurrentActive(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[]`)
	}))
	defer upstream.Close()
	a, err := New(Config{Upstream: upstream.URL, Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := httptest.NewRequest("GET", "/api/v1/popular", nil)
		r.Header.Set(KeyHeader, testKey)
		a.ServeHTTP(httptest.NewRecorder(), r)
	}()
	<-entered
	var b bytes.Buffer
	a.WriteMetrics(&b)
	if !strings.Contains(b.String(), `directfin_invidious_active_requests{family="metadata"} 1`+"\n") {
		t.Error("active missing")
	}
	close(release)
	<-done
	b.Reset()
	a.WriteMetrics(&b)
	if !strings.Contains(b.String(), `directfin_invidious_active_requests{family="metadata"} 0`+"\n") {
		t.Error("active leaked")
	}
}

func TestMetricWriterCopy(t *testing.T) {
	raw := httptest.NewRecorder()
	w := &metricWriter{ResponseWriter: raw}
	n, err := w.ReadFrom(strings.NewReader("hello"))
	if err != nil || n != 5 || w.bytes != 5 || w.status != 200 || raw.Body.String() != "hello" {
		t.Fatal("copy accounting", n, err, w.bytes, w.status)
	}
}

// Isolate instrumentation overhead for an authenticated stats request. This
// measures the in-process handler, not network playback or database latency.
func BenchmarkAdapterStats(b *testing.B) {
	a, err := New(Config{Upstream: "http://example.invalid", Key: testKey})
	if err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/v1/stats", nil)
	req.Header.Set(KeyHeader, testKey)
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"unobserved", a.serveHTTP}, {"observed", a.ServeHTTP},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				tc.handler(httptest.NewRecorder(), req)
			}
		})
	}
}
