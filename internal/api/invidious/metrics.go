package invidious

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// Bounded cardinality: no request-derived strings are used as labels.
var metricFamilies = [...]string{"account", "feed", "media", "playback_metadata", "search", "artwork", "metadata", "other"}
var metricOutcomes = [...]string{"2xx", "3xx", "4xx", "429", "5xx", "503", "other"}

const nonMediaWriteTimeout = 30 * time.Second

type requestMetrics struct {
	active, bytes, nanos, completed atomic.Int64
	outcomes                        [len(metricOutcomes)]atomic.Int64
}
type adapterMetrics struct {
	families     [len(metricFamilies)]requestMetrics
	partialFeeds atomic.Int64
}

func metricFamily(path string) int {
	switch {
	case path == "/api/v1/auth/feed":
		return 1
	case path == "/login" || strings.HasPrefix(path, "/api/v1/auth/"):
		return 0
	case path == "/videoplayback":
		return 2
	case videoPath.MatchString(path) || dashPath.MatchString(path):
		return 3
	case path == "/api/v1/search" || path == "/api/v1/search/suggestions":
		return 4
	case imagePath.MatchString(path):
		return 5
	case metadataPath.MatchString(path) || assetPath.MatchString(path) || path == "/api/v1/stats":
		return 6
	default:
		return 7
	}
}
func metricOutcome(status int) int {
	switch {
	case status >= 200 && status < 300:
		return 0
	case status >= 300 && status < 400:
		return 1
	case status == 429:
		return 3
	case status >= 400 && status < 500:
		return 2
	case status == 503:
		return 5
	case status >= 500 && status < 600:
		return 4
	default:
		return 6
	}
}

type metricWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *metricWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *metricWriter) WriteHeader(code int) {
	// Informational responses do not commit the final status.
	if w.status != 0 {
		return
	}
	if code >= 200 || code == 101 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *metricWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}
func (w *metricWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if f, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err := f.ReadFrom(r)
		w.bytes += n
		return n, err
	}
	return io.Copy(struct{ io.Writer }{w}, r)
}

func (a *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	family := metricFamily(r.URL.Path)
	m := &a.metrics.families[family]
	m.active.Add(1)
	start := time.Now()
	ow := &metricWriter{ResponseWriter: w}
	finished := false
	defer func() {
		m.active.Add(-1)
		status := ow.status
		if !finished {
			status = 500
		} else if status == 0 {
			status = 200
		}
		m.outcomes[metricOutcome(status)].Add(1)
		m.bytes.Add(ow.bytes)
		m.nanos.Add(time.Since(start).Nanoseconds())
		m.completed.Add(1)
		if finished && family == 1 && status >= 200 && status < 300 && ow.Header().Get("X-Directfin-Feed-Partial") == "true" {
			a.metrics.partialFeeds.Add(1)
		}
	}()
	// Bound slow non-media writes without applying a whole-response deadline
	// to a potentially hours-long audio/video stream. In-process test writers
	// may not support deadlines. The real net/http server does.
	if family != 2 {
		controller := http.NewResponseController(w)
		// net/http clears the deadline after flushing the completed response.
		// Clearing here would leave that final buffered write unbounded.
		_ = controller.SetWriteDeadline(start.Add(nonMediaWriteTimeout))
	}
	a.serveHTTP(ow, r)
	finished = true
}

// WriteMetrics appends fixed-cardinality, process-local Prometheus samples.
// Only the existing authenticated monitoring endpoint should call this.
func (a *Adapter) WriteMetrics(w io.Writer) {
	fmt.Fprintln(w, "# TYPE directfin_invidious_requests_total counter")
	for i, family := range metricFamilies {
		for j, outcome := range metricOutcomes {
			fmt.Fprintf(w, "directfin_invidious_requests_total{family=%q,outcome=%q} %d\n", family, outcome, a.metrics.families[i].outcomes[j].Load())
		}
	}
	for _, def := range []struct {
		name, kind string
		read       func(*requestMetrics) int64
	}{
		{"active_requests", "gauge", func(m *requestMetrics) int64 { return m.active.Load() }},
		{"response_bytes_total", "counter", func(m *requestMetrics) int64 { return m.bytes.Load() }},
	} {
		fmt.Fprintf(w, "# TYPE directfin_invidious_%s %s\n", def.name, def.kind)
		for i, family := range metricFamilies {
			fmt.Fprintf(w, "directfin_invidious_%s{family=%q} %d\n", def.name, family, def.read(&a.metrics.families[i]))
		}
	}
	fmt.Fprintln(w, "# TYPE directfin_invidious_request_duration_seconds summary")
	for i, family := range metricFamilies {
		fmt.Fprintf(w, "directfin_invidious_request_duration_seconds_sum{family=%q} %.9f\n", family, float64(a.metrics.families[i].nanos.Load())/1e9)
		fmt.Fprintf(w, "directfin_invidious_request_duration_seconds_count{family=%q} %d\n", family, a.metrics.families[i].completed.Load())
	}
	fmt.Fprintf(w, "# TYPE directfin_invidious_partial_feeds_total counter\ndirectfin_invidious_partial_feeds_total %d\n", a.metrics.partialFeeds.Load())
	type pool struct {
		name  string
		slots chan struct{}
	}
	pools := []pool{
		{"authentication", a.authSlots}, {"upstream", a.slots}, {"media", a.mediaSlots}, {"account", a.accountSlots},
	}
	if a.feed != nil {
		pools = append(pools, pool{"feed_assembly", a.feed.jobs}, pool{"feed_fetch", a.feed.workers})
	}
	if a.catalog != nil {
		pools = append(pools, pool{"catalog", a.catalog.slots}, pool{"radio", a.catalog.radioSlots})
	}
	fmt.Fprintln(w, "# TYPE directfin_invidious_limiter_in_use gauge")
	for _, p := range pools {
		if p.slots != nil {
			fmt.Fprintf(w, "directfin_invidious_limiter_in_use{pool=%q} %d\n", p.name, len(p.slots))
		}
	}
	fmt.Fprintln(w, "# TYPE directfin_invidious_limiter_capacity gauge")
	for _, p := range pools {
		if p.slots != nil {
			fmt.Fprintf(w, "directfin_invidious_limiter_capacity{pool=%q} %d\n", p.name, cap(p.slots))
		}
	}
}
