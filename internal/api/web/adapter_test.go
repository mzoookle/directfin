package web

import (
	"crypto/sha256"
	"directfin/internal/auth"
	"directfin/internal/library"
	"encoding/base64"
	"html"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestBrowseCast(t *testing.T) {
	p := filepath.Join(t.TempDir(), "movie.mp4")
	os.WriteFile(p, []byte("0123456789"), 0600)
	i := &library.Item{ID: "movie", Name: "<script>alert(1)</script>", Parent: "movies", Files: []string{p}, Sizes: map[string]int64{p: 10}}
	v := &library.Item{ID: "movies", Name: "Movies"}
	s := &library.Store{}
	s.Store(&library.Index{Items: map[string]*library.Item{i.ID: i, v.ID: v}, Views: []*library.Item{v}})
	a := &Adapter{Store: s, Credentials: auth.New("media", "long-password", strings.Repeat("x", 32), "directfin"), Cast: true, CastBase: "https://media.example.test", Limiter: &auth.Limiter{}}
	call := func(method, path string, login, rangeRequest bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if login {
			r.SetBasicAuth("media", "long-password")
		}
		if rangeRequest {
			r.Header.Set("Range", "bytes=2-4")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "/browse/", false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := call("GET", "/browse/?parent=movies", true, false)
	if w.Code != 200 || strings.Contains(w.Body.String(), "<script>alert(1)</script>") || !strings.Contains(w.Body.String(), "MP4") || !strings.Contains(w.Body.String(), "/browse/cast?") {
		t.Fatal(w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `/browse/logo.svg`) || !strings.Contains(w.Body.String(), `/browse/favicon.svg`) {
		t.Fatal("branding not rendered")
	}
	csp := w.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "upgrade-insecure-requests") || strings.Contains(csp, "gstatic") || strings.Contains(w.Body.String(), "sender.js") {
		t.Fatal("SDK policy leaked into library page", csp)
	}

	match := regexp.MustCompile(`href="(/browse/media/[^\"]+)"`).FindStringSubmatch(w.Body.String())
	if len(match) != 2 {
		t.Fatal(w.Body.String())
	}
	link := html.UnescapeString(match[1])
	castMatch := regexp.MustCompile(`class="copy-cast" data-url="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(castMatch) != 2 || html.UnescapeString(castMatch[1]) != a.CastBase+link || !strings.Contains(w.Body.String(), "Copy media URL") || !strings.Contains(w.Body.String(), "Cast media origin") {
		t.Fatal("Cast URL does not match signed playback link")
	}
	castLink := regexp.MustCompile(`href="(/browse/cast\?[^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(castLink) != 2 {
		t.Fatal("missing controller link")
	}
	controller := html.UnescapeString(castLink[1])
	if w := call("GET", controller, false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	// Receiver can use plain HTTP while the SDK stays HTTPS-only.
	a.CastBase = "http://192.168.1.20:8096"
	cw := call("GET", controller, true, false)
	if cw.Code != 200 || !strings.Contains(cw.Body.String(), "google-cast-launcher") {
		t.Fatal(cw.Code, cw.Body.String())
	}
	if !strings.Contains(cw.Body.String(), `class="cast-mark"`) || strings.Contains(cw.Body.String(), `/browse/logo.svg`) {
		t.Fatal("Cast branding must remain inline")
	}
	ccsp := cw.Header().Get("Content-Security-Policy")
	if !strings.Contains(ccsp, "upgrade-insecure-requests") || !strings.Contains(ccsp, "https://www.gstatic.com") || strings.Contains(ccsp, "http://www.gstatic.com") || strings.Contains(ccsp, "'unsafe-eval'") {
		t.Fatal(ccsp)
	}
	script := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(cw.Body.String())
	if len(script) != 2 {
		t.Fatal("missing inline script")
	}
	hash := sha256.Sum256([]byte(script[1]))
	if !strings.Contains(ccsp, "'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'") {
		t.Fatal("inline script CSP hash mismatch")
	}
	cm := regexp.MustCompile(`class="cast" data-url="([^"]+)"`).FindStringSubmatch(cw.Body.String())
	if len(cm) != 2 {
		t.Fatal("missing media URL")
	}
	cu, err := url.Parse(html.UnescapeString(cm[1]))
	if err != nil || cu.Scheme != "http" || cu.Host != "192.168.1.20:8096" {
		t.Fatal("receiver URL scheme changed")
	}
	if w := call("GET", cu.RequestURI(), false, true); w.Code != 206 {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/browse/cast?item=movie&source=invalid", true, false); w.Code != 404 {
		t.Fatal(w.Code)
	}

	w = call("GET", link, false, true)
	if w.Code != 206 || w.Body.String() != "234" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal(w.Code, w.Body.String())
	}
	u, _ := url.Parse(link)
	if w := call("GET", u.Path, false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("GET", strings.Replace(link, "/movie/", "/different/", 1), false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	expired := a.Credentials.StreamGrantFor("web", i.ID, library.ID(p), time.Now().Add(-time.Minute))
	if w := call("GET", u.Path+"?grant="+expired, false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("OPTIONS", link, false, false); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w := call("HEAD", link, false, false); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	a.Cast = false
	if w := call("GET", controller, true, false); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/browse/?parent=movies", true, false); strings.Contains(w.Body.String(), "sender.js") || strings.Contains(w.Header().Get("Content-Security-Policy"), "chrome-extension:") || strings.Contains(w.Header().Get("Content-Security-Policy"), "'unsafe-inline'") || strings.Contains(w.Header().Get("Content-Security-Policy"), "upgrade-insecure-requests") {
		t.Fatal("Cast exceptions enabled when disabled")
	}
}
