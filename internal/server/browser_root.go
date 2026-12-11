package server

import (
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// Only explicit HTML navigation on the shared listener is redirected. Root
// API requests, including Plex discovery, must keep their existing semantics.
func browserRootRequest(r *http.Request) bool {
	if r.URL.Path != "/" || r.URL.RawQuery != "" || r.URL.ForceQuery || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	for _, header := range r.Header.Values("Accept") {
		for _, value := range strings.Split(header, ",") {
			media, params, err := mime.ParseMediaType(strings.TrimSpace(value))
			if err != nil || media != "text/html" {
				continue
			}
			if raw, ok := params["q"]; ok {
				q, err := strconv.ParseFloat(raw, 64)
				if err != nil || !(q > 0 && q <= 1) {
					continue
				}
			}
			return true
		}
	}
	return false
}
