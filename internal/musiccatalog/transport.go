// Package musiccatalog contains protocol-neutral helpers for the private
// YouTube Music metadata service. Callers retain their own authorization,
// admission, timeout, HTTP transport and protocol-specific presentation.
package musiccatalog

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// Endpoint builds only fixed, read-only sidecar routes. The origin is operator
// configured, never chosen by a search result or an incoming client request.
func Endpoint(origin *url.URL, path string, query url.Values) (*url.URL, error) {
	if origin == nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Hostname() == "" || origin.User != nil || origin.Opaque != "" || origin.Fragment != "" || origin.RawQuery != "" || origin.ForceQuery || (origin.Path != "" && origin.Path != "/") || origin.RawPath != "" {
		return nil, errors.New("invalid catalog origin")
	}
	switch path {
	case "/v1/search", "/v1/artists", "/v1/albums", "/v1/artist", "/v1/album", "/v1/radio", "/v1/lyrics":
	default:
		return nil, errors.New("invalid catalog operation")
	}
	u := *origin
	u.Path, u.RawPath, u.RawQuery = path, "", query.Encode()
	return &u, nil
}

// ReadBody limits metadata bytes, including bytes decompressed by the caller's
// HTTP transport. It never closes the body: the caller owns the response.
// The optional MIME check preserves the stricter Invidious adapter policy;
// older Subsonic upstreams may omit or mislabel the JSON content type.
func ReadBody(resp *http.Response, limit int64, requireJSON bool) ([]byte, error) {
	if resp == nil || resp.Body == nil || resp.StatusCode != http.StatusOK || limit < 1 || limit > 16<<20 {
		return nil, errors.New("metadata response unavailable")
	}
	if requireJSON {
		typ, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || typ != "application/json" {
			return nil, errors.New("unexpected metadata content type")
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid upstream metadata size")
	}
	return data, nil
}

// ArtworkURL accepts only the catalog's supported HTTPS image hosts. This is
// not a generic proxy: callers must register trusted catalog references and
// use a credential-free, redirect-blocking transport to retrieve images.
func ArtworkURL(raw string) *url.URL {
	if len(raw) == 0 || len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n\t ") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Path == "" || (u.Port() != "" && u.Port() != "443") {
		return nil
	}
	switch strings.ToLower(u.Hostname()) {
	case "lh3.googleusercontent.com", "lh4.googleusercontent.com", "lh5.googleusercontent.com", "lh6.googleusercontent.com", "yt3.ggpht.com", "yt3.googleusercontent.com":
		return u
	}
	return nil
}
