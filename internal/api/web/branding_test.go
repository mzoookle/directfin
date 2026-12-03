package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrandAssets(t *testing.T) {
	a := &Adapter{}
	for _, name := range []string{"logo.svg", "favicon.svg"} {
		for _, method := range []string{"GET", "HEAD"} {
			w := httptest.NewRecorder()
			a.ServeHTTP(w, httptest.NewRequest(method, "/browse/"+name, nil))
			if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal(name, method, w.Code, w.Header())
			}
			if method == "HEAD" && w.Body.Len() != 0 {
				t.Fatal("HEAD body")
			}
			if method == "GET" && (!strings.HasPrefix(w.Body.String(), "<svg ") || strings.Contains(w.Body.String(), "<script")) {
				t.Fatal("invalid static SVG")
			}
		}
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/browse/unknown.svg", nil))
	if w.Code != 404 {
		t.Fatal("unknown asset", w.Code)
	}
}
