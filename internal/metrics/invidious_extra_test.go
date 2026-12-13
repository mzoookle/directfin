package metrics_test

import (
	"directfin/internal/api/invidious"
	"directfin/internal/library"
	"directfin/internal/metrics"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvidiousMetricsProtectedScrape(t *testing.T) {
	key := strings.Repeat("a", 32)
	a, err := invidious.New(invidious.Config{Upstream: "http://example.invalid", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	m := &metrics.Monitor{Store: &library.Store{}, MetricsToken: strings.Repeat("b", 32), ExtraMetrics: a.WriteMetrics}
	req := httptest.NewRequest("GET", "/api/v1/stats", nil)
	req.Header.Set(invidious.KeyHeader, key)
	a.ServeHTTP(httptest.NewRecorder(), req)
	for _, tc := range []struct {
		token   string
		status  int
		present bool
	}{
		{"", 401, false}, {"Bearer " + key, 401, false}, {"Bearer " + m.MetricsToken, 200, true},
	} {
		r := httptest.NewRequest("GET", "/metrics", nil)
		r.Header.Set("Authorization", tc.token)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), `directfin_invidious_requests_total{family="metadata",outcome="2xx"} 1`+"\n") != tc.present {
			t.Fatal("unexpected scrape", w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", "/metrics", nil)
	r.Header.Set(invidious.KeyHeader, key)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 404 || strings.Contains(w.Body.String(), "directfin_invidious_requests_total") {
		t.Fatal("metrics exposed on Invidious listener")
	}
	m.MetricsToken = ""
	w = httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 404 {
		t.Fatal("disabled metrics endpoint exposed")
	}
}
