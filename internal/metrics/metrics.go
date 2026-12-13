package metrics

import (
	"crypto/subtle"
	"directfin/internal/library"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	runtimeMetrics "runtime/metrics"
	"strings"
	"sync/atomic"
	"time"
)

type M = map[string]any

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

type Monitor struct {
	MusicRequired, VideoRequired                                                                           bool
	MusicScanning                                                                                          atomic.Bool
	MusicLastScan, VideoScanNanos, MusicHits, MusicMisses, MusicWalkNanos, MusicReadNanos, MusicIndexNanos atomic.Int64
	CacheLoads, CacheWrites, CacheErrors                                                                   atomic.Int64

	Scanning                                                                                 atomic.Bool
	MusicScanNanos, AudioStreams                                                             atomic.Int64
	Store                                                                                    *library.Store
	Handler                                                                                  http.Handler
	Classify                                                                                 func(string) string
	Draining                                                                                 atomic.Bool
	Requests, Bytes, Active, Streams, Failures, ScanSuccess, ScanErrors, LastScan, ScanNanos atomic.Int64
	MetricsToken                                                                             string

	// ExtraMetrics is configured at startup; the protected scrape endpoint is its only caller.
	ExtraMetrics func(io.Writer)
}
type observedWriter struct {
	http.ResponseWriter
	status int
	Bytes  int64
}

func (w *observedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedWriter) WriteHeader(n int) {
	if w.status == 0 {
		w.status = n
		w.ResponseWriter.WriteHeader(n)
	}
}
func (w *observedWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	n, e := w.ResponseWriter.Write(b)
	w.Bytes += int64(n)
	return n, e
}
func (w *observedWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	if f, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, e := f.ReadFrom(r)
		w.Bytes += n
		return n, e
	}
	return io.Copy(struct{ io.Writer }{w}, r)
}
func (s *Monitor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o := s
	// All adapters may return private library data or bearer credentials.
	// Keep shared HTTP caches and browser MIME sniffing out of that boundary.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	// Web and Cast replace this with their explicit, narrower document policy.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" || r.URL.Path == "/readyz/video" || r.URL.Path == "/readyz/music" {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/healthz":
			write(w, M{"status": "ok"})
		case "/readyz", "/readyz/video", "/readyz/music":
			x := s.Store.Load()
			video := x != nil && x.Items != nil
			music := x != nil && x.Music != nil
			ready := x != nil && (!s.VideoRequired || video) && (!s.MusicRequired || music)
			if r.URL.Path == "/readyz/video" {
				if !s.VideoRequired {
					http.NotFound(w, r)
					return
				}
				ready = video
			}
			if r.URL.Path == "/readyz/music" {
				if !s.MusicRequired {
					http.NotFound(w, r)
					return
				}
				ready = music
			}
			if o.Draining.Load() || !ready {
				http.Error(w, "Not ready", 503)
				return
			}
			write(w, M{"status": "ready"})
		case "/metrics":
			if o.MetricsToken == "" {
				http.NotFound(w, r)
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+o.MetricsToken)) != 1 {
				http.Error(w, "Unauthorized", 401)
				return
			}
			s.metrics(w)
		}
		return
	}
	family := "other"
	if s.Classify != nil {
		family = s.Classify(r.URL.Path)
	}
	start := time.Now()
	ow := &observedWriter{ResponseWriter: w}
	o.Active.Add(1)
	if family == "video" {
		o.Streams.Add(1)
	}
	if family == "audio" {
		o.AudioStreams.Add(1)
	}
	defer func() {
		o.Active.Add(-1)
		if family == "video" {
			o.Streams.Add(-1)
		}
		if family == "audio" {
			o.AudioStreams.Add(-1)
		}
		o.Requests.Add(1)
		o.Bytes.Add(ow.Bytes)
		if ow.status >= 400 {
			o.Failures.Add(1)
		}
		method := r.Method
		switch method {
		case "GET", "HEAD", "POST", "OPTIONS":
		default:
			method = "OTHER"
		}
		slog.Debug("request", "route", safeRoute(r.URL.Path), "family", family, "method", method, "status", ow.status, "bytes", ow.Bytes, "duration_ms", time.Since(start).Milliseconds())
		if ow.status == 429 || ow.status >= 500 {
			slog.Warn("request unsuccessful", "family", family, "status", ow.status)
		}
	}()
	if o.Draining.Load() {
		http.Error(ow, "Shutting down", 503)
		return
	}
	s.Handler.ServeHTTP(ow, r)
}
func (s *Monitor) metrics(w http.ResponseWriter) {
	o := s
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	x := s.Store.Load()
	counts := map[string]int{}
	if x != nil {
		for _, i := range x.Items {
			counts[i.Type]++
		}
	}
	if x != nil && x.Music != nil {
		counts["MusicArtist"] = len(x.Music.Artists)
		counts["MusicAlbum"] = len(x.Music.Albums)
		counts["Audio"] = len(x.Music.Tracks)
	}
	for _, kind := range []string{"Movie", "Series", "Season", "Episode", "MusicArtist", "MusicAlbum", "Audio"} {
		fmt.Fprintf(w, "directfin_library_items{type=%q} %d\n", kind, counts[kind])
	}
	for _, m := range []struct {
		name, kind string
		value      int64
	}{{"http_requests_total", "counter", o.Requests.Load()}, {"http_error_responses_total", "counter", o.Failures.Load()}, {"http_response_bytes_total", "counter", o.Bytes.Load()}, {"http_active_requests", "gauge", o.Active.Load()}, {"active_video_requests", "gauge", o.Streams.Load()}, {"scan_success_total", "counter", o.ScanSuccess.Load()}, {"scan_errors_total", "counter", o.ScanErrors.Load()}, {"last_successful_scan_timestamp_seconds", "gauge", o.LastScan.Load()}} {
		fmt.Fprintf(w, "# TYPE directfin_%s %s\ndirectfin_%s %d\n", m.name, m.kind, m.name, m.value)
	}
	fmt.Fprintf(w, "# TYPE directfin_active_audio_requests gauge\ndirectfin_active_audio_requests %d\n# TYPE directfin_last_music_scan_duration_seconds gauge\ndirectfin_last_music_scan_duration_seconds %.6f\n", o.AudioStreams.Load(), float64(o.MusicScanNanos.Load())/1e9)
	fmt.Fprintf(w, "# TYPE directfin_last_scan_duration_seconds gauge\ndirectfin_last_scan_duration_seconds %.6f\n", float64(o.ScanNanos.Load())/1e9)
	for _, v := range []struct {
		name string
		n    int64
		kind string
	}{
		{"music_scan_cache_hits", o.MusicHits.Load(), "gauge"}, {"music_scan_cache_misses", o.MusicMisses.Load(), "gauge"},
		{"music_cache_loads_total", o.CacheLoads.Load(), "counter"}, {"music_cache_writes_total", o.CacheWrites.Load(), "counter"}, {"music_cache_errors_total", o.CacheErrors.Load(), "counter"},
	} {
		fmt.Fprintf(w, "# TYPE directfin_%s %s\ndirectfin_%s %d\n", v.name, v.kind, v.name, v.n)
	}
	for _, v := range []struct {
		name string
		n    int64
	}{
		{"last_video_scan_duration_seconds", o.VideoScanNanos.Load()}, {"last_music_walk_and_read_duration_seconds", o.MusicWalkNanos.Load()}, {"last_music_metadata_worker_seconds", o.MusicReadNanos.Load()}, {"last_music_index_duration_seconds", o.MusicIndexNanos.Load()},
	} {
		fmt.Fprintf(w, "# TYPE directfin_%s gauge\ndirectfin_%s %.6f\n", v.name, v.name, float64(v.n)/1e9)
	}
	fmt.Fprintln(w, "# TYPE directfin_library_ready gauge")
	for _, v := range []struct {
		name  string
		ready bool
	}{{"video", s.VideoRequired && x != nil && x.Items != nil && !s.Draining.Load()}, {"music", s.MusicRequired && x != nil && x.Music != nil && !s.Draining.Load()}} {
		n := 0
		if v.ready {
			n = 1
		}
		fmt.Fprintf(w, "directfin_library_ready{library=%q} %d\n", v.name, n)
	}
	runtimeStats(w)
	if s.ExtraMetrics != nil {
		s.ExtraMetrics(w)
	}

}

// Only known literal route segments are logged; arbitrary segments may contain credentials.
func safeRoute(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 1 && parts[0] == "" {
		return "/"
	}
	for i, p := range parts {
		p = strings.ToLower(p)
		switch p {
		case "rest", "ping.view", "getlicense.view", "getartists.view", "getartist.view", "getalbum.view", "getalbumlist2.view", "getalbumlist.view", "getmusicfolders.view", "getmusicdirectory.view", "getindexes.view", "search3.view", "search2.view", "stream.view", "download.view", "getcoverart.view", "getscanstatus.view", "getgenres.view", "getsong.view", "scrobble.view", "browse", "music", "music-art", "audio", "dlna", "media", "art", "device.xml", "content.xml", "connection.xml", "control", "sender.js", "style.css", "jellyfin", "emby", "plex", "system", "info", "public", "ping", "users", "authenticatebyname", "me", "views", "items", "useritems", "userviews", "shows", "seasons", "episodes", "playbackinfo", "videos", "stream", "images", "primary", "backdrop", "quickconnect", "enabled", "web", "index.html", "library", "identity", "search", "sections", "metadata", "parts", "sessions", "playing", "progress", "stopped", "capabilities", "full", "socket", "displaypreferences", "configuration", "branding", "configurationpage", "localization", "cultures", "countries", "plugins", "livetv", "channels", "mediasegments", "suggestions", "latest", "resume", "nextup", "genres", "studios", "persons", "artists", "specialfeatures", "similar", "themesongs", "themevideos", "thememedia", "intros", "localtrailers", "userimage", "trailers", "collections", "ancestors":
			parts[i] = p
		default:
			parts[i] = "{segment}"
		}
	}
	return "/" + strings.Join(parts, "/")
}

// Fixed-cardinality standard-library metrics. No collector dependency.
func runtimeStats(w io.Writer) {
	defs := []struct{ path, name, kind string }{
		{"/memory/classes/heap/objects:bytes", "go_heap_alloc_bytes", "gauge"},
		{"/gc/heap/live:bytes", "go_heap_live_bytes", "gauge"},
		{"/gc/heap/goal:bytes", "go_heap_goal_bytes", "gauge"},
		{"/memory/classes/heap/released:bytes", "go_heap_released_bytes", "gauge"},
		{"/memory/classes/total:bytes", "go_memory_sys_bytes", "gauge"},
		{"/memory/classes/heap/stacks:bytes", "go_heap_stack_bytes", "gauge"},
		{"/gc/cycles/total:gc-cycles", "go_gc_cycles_total", "counter"},
		{"/gc/heap/allocs:bytes", "go_heap_allocated_bytes_total", "counter"},
		{"/gc/heap/frees:bytes", "go_heap_freed_bytes_total", "counter"},
		{"/gc/heap/objects:objects", "go_heap_objects", "gauge"},
		{"/sched/goroutines:goroutines", "go_goroutines", "gauge"},
		{"/sched/gomaxprocs:threads", "go_gomaxprocs", "gauge"},
		{"/cpu/classes/gc/total:cpu-seconds", "go_gc_cpu_seconds_total", "counter"},
		{"/cpu/classes/user:cpu-seconds", "go_user_cpu_seconds_total", "counter"},
	}
	samples := make([]runtimeMetrics.Sample, len(defs))
	for i, d := range defs {
		samples[i].Name = d.path
	}
	runtimeMetrics.Read(samples)
	for i, v := range samples {
		d := defs[i]
		switch v.Value.Kind() {
		case runtimeMetrics.KindUint64:
			fmt.Fprintf(w, "# TYPE directfin_%s %s\ndirectfin_%s %d\n", d.name, d.kind, d.name, v.Value.Uint64())
		case runtimeMetrics.KindFloat64:
			fmt.Fprintf(w, "# TYPE directfin_%s %s\ndirectfin_%s %.9g\n", d.name, d.kind, d.name, v.Value.Float64())
		}
	}
}
