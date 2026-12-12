package musiccatalog

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestEndpoint(t *testing.T) {
	origin, _ := url.Parse("http://catalog:8080/")
	for _, path := range []string{"/v1/search", "/v1/artists", "/v1/albums", "/v1/artist", "/v1/album", "/v1/radio", "/v1/lyrics"} {
		u, err := Endpoint(origin, path, url.Values{"q": {"a&b=../https://elsewhere"}})
		if err != nil || u.Host != origin.Host || u.Path != path || u.Query().Get("q") != "a&b=../https://elsewhere" || origin.Path != "/" {
			t.Fatalf("endpoint: %v %v", u, err)
		}
	}
	for _, path := range []string{"/", "/v1/../search", "https://evil.invalid/v1/search", "//evil.invalid/v1/search", "/v1/search?x=1", "/v1/%73earch"} {
		if _, err := Endpoint(origin, path, nil); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	for _, raw := range []string{"ftp://catalog", "http://user:pass@catalog", "https://catalog/path", "https://catalog/?q=1", "https://catalog/#fragment", "https://catalog/?", "https://catalog/%2f"} {
		u, _ := url.Parse(raw)
		if _, err := Endpoint(u, "/v1/search", nil); err == nil {
			t.Fatalf("accepted origin %q", raw)
		}
	}
}
func TestReadBody(t *testing.T) {
	for _, tc := range []struct {
		name, body, mime string
		status           int
		strict, ok       bool
	}{
		{"strict valid", "{}", "application/json; charset=utf-8", 200, true, true},
		{"strict missing", "{}", "", 200, true, false},
		{"legacy missing", "{}", "", 200, false, true},
		{"strict HTML", "{}", "text/html", 200, true, false},
		{"redirect", "{}", "application/json", 302, false, false},
		{"denied", "{}", "application/json", 403, true, false},
		{"oversize", "12345", "application/json", 200, false, false},
		{"exact limit", "1234", "application/json", 200, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {tc.mime}}, Body: io.NopCloser(strings.NewReader(tc.body))}
			got, err := ReadBody(res, 4, tc.strict)
			if (err == nil) != tc.ok || tc.ok && string(got) != tc.body {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
func TestArtworkURL(t *testing.T) {
	for _, raw := range []string{"https://lh3.googleusercontent.com/image=s400", "https://YT3.GGPHT.COM/image", "https://lh6.googleusercontent.com:443/image"} {
		if ArtworkURL(raw) == nil {
			t.Fatalf("rejected %q", raw)
		}
	}
	for _, raw := range []string{"http://lh3.googleusercontent.com/image", "https://lh3.googleusercontent.com.evil.invalid/image", "https://lh3.googleusercontent.com@evil.invalid/image", "https://evil.invalid/image", "https://lh3.googleusercontent.com:444/image", "https://lh3.googleusercontent.com/image#x", "https://lh3.googleusercontent.com/ a", "https://lh3.googleusercontent.com", "https://lh3.googleusercontent.com/\\evil", ""} {
		if ArtworkURL(raw) != nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
