package invidious

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const browserAccountEnv = "DIRECTFIN_INVIDIOUS_BROWSER_ACCOUNT_ENABLED"
const browserAccountRoot = "/api/v1/browser/account/"
const browserAccountHeader = "X-Directfin-Browser-Account"

// Explicit method/path pairs; do not expose future native routes automatically.
var browserAccountRoutes = []struct {
	path    *regexp.Regexp
	methods string
}{
	{regexp.MustCompile(`^history$`), "GET, DELETE"},
	{regexp.MustCompile(`^history/[A-Za-z0-9_-]{11}$`), "POST, DELETE"},
	{regexp.MustCompile(`^history/[A-Za-z0-9_-]{11}/progress$`), "GET, POST, PUT"},
	{regexp.MustCompile(`^subscriptions$`), "GET"},
	{regexp.MustCompile(`^subscriptions/UC[A-Za-z0-9_-]{22}$`), "POST, DELETE"},
	{regexp.MustCompile(`^feed$`), "GET"},
	{regexp.MustCompile(`^playlists$`), "GET, POST"},
	{regexp.MustCompile(`^playlists/IVPLdf[0-9a-f]{32}$`), "GET, PATCH, DELETE"},
	{regexp.MustCompile(`^playlists/IVPLdf[0-9a-f]{32}/videos$`), "POST"},
	{regexp.MustCompile(`^playlists/IVPLdf[0-9a-f]{32}/videos/[0-9a-f]{32}$`), "DELETE"},
	{regexp.MustCompile(`^watch_later$`), "GET"},
	{regexp.MustCompile(`^watch_later/[A-Za-z0-9_-]{11}$`), "PUT, DELETE"},
}

func browserAccountMethods(path string) string {
	for _, route := range browserAccountRoutes {
		if route.path.MatchString(path) {
			return route.methods
		}
	}
	return ""
}
func browserAccountMethodAllowed(method, methods string) bool {
	for _, m := range strings.Split(methods, ", ") {
		if m == method && m != "" {
			return true
		}
	}
	return false
}

// Separate non-cookie browser API. The personal key already authorizes a
// native login; here it is checked on every request with no ambient session.
// The exact Origin and mandatory non-simple header prevent cookie/CSRF use.
func (a *Adapter) serveBrowserAccount(w http.ResponseWriter, r *http.Request) {
	if !a.browserAccountEnabled || a.history == nil || a.auth == nil || a.public == nil || a.public.Scheme != "https" {
		fail(w, 404, "browser account API disabled")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Origin")
	if r.URL.RawPath != "" || strings.Contains(r.URL.EscapedPath(), "%") || len(r.URL.RawQuery) > 1024 || len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Authorization")) != 0 {
		fail(w, 400, "invalid browser account request")
		return
	}
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		fail(w, 403, "browser account origin denied")
		return
	}
	origin := origins[0]
	if _, ok := a.corsOrigins[origin]; !ok {
		fail(w, 403, "browser account origin denied")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, browserAccountRoot)
	methods := browserAccountMethods(path)
	if methods == "" {
		fail(w, 404, "unsupported browser account route")
		return
	}
	historyRoute := path == "history" || strings.HasPrefix(path, "history/")
	if r.Method == http.MethodOptions {
		allowedHeaders := "Accept, Content-Type, X-Directfin-API-Key, X-Directfin-Browser-Account"
		if historyRoute {
			allowedHeaders += ", " + CatalogHeader
		}
		w.Header().Add("Vary", "Access-Control-Request-Method")
		w.Header().Add("Vary", "Access-Control-Request-Headers")
		targets := r.Header.Values("Access-Control-Request-Method")
		if len(targets) != 1 || !browserAccountMethodAllowed(targets[0], methods) || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			fail(w, 403, "browser account preflight denied")
			return
		}
		for _, value := range r.Header.Values("Access-Control-Request-Headers") {
			for _, h := range strings.Split(value, ",") {
				if historyRoute && strings.EqualFold(strings.TrimSpace(h), CatalogHeader) {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(h)) {
				case "accept", "content-type", "x-directfin-api-key", "x-directfin-browser-account":
				default:
					fail(w, 403, "browser account preflight denied")
					return
				}
			}
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", methods+", OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", allowedHeaders)
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(204)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After, X-Directfin-Feed-Partial")
	if !browserAccountMethodAllowed(r.Method, methods) {
		fail(w, 405, "method not allowed")
		return
	}
	marker := r.Header.Values(browserAccountHeader)
	if len(marker) != 1 || marker[0] != "1" || len(r.TransferEncoding) != 0 {
		fail(w, 403, "invalid browser account request")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		fail(w, 400, "invalid account query")
		return
	}
	for _, v := range q {
		if len(v) != 1 {
			fail(w, 400, "invalid account query")
			return
		}
	}
	// Never remove an entire mixed local/remote playlist from the browser UI.
	if r.Method == http.MethodDelete && strings.HasPrefix(path, "playlists/") && strings.Count(path, "/") == 1 && q.Get("remote_only") != "true" {
		fail(w, 400, "remote-only playlist deletion required")
		return
	}
	subject, status := a.authorize(r)
	if status != 0 {
		authFailure(w, status)
		return
	}
	// No browser-controlled identity, login or SID is passed into native admission.
	// The existing operation handlers perform the same transactional checks.
	native := r.Clone(r.Context())
	native.URL.Path = "/api/v1/auth/" + path
	native.URL.RawPath = ""
	a.serveHistoryOperation(w, native, subject, q, false)
}
