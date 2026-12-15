package invidious

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const metadataCORSEnv = "DIRECTFIN_INVIDIOUS_CORS_ALLOWED_ORIGINS"

var metadataCORSPath = regexp.MustCompile(`^/(api/v1/(stats|search|videos/[A-Za-z0-9_-]{11})|vi/[A-Za-z0-9_-]{11}/mqdefault\.jpg)$`)

// Explicit HTTPS browser origins only. Never accept a wildcard or an origin
// containing credentials, paths, queries or fragments. Empty disables CORS.
func parseMetadataCORSOrigins(raw string) (map[string]struct{}, error) {
	origins := make(map[string]struct{})
	if raw == "" {
		return origins, nil
	}
	if len(raw) > 4096 {
		return nil, errors.New("invalid " + metadataCORSEnv)
	}
	for _, item := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(item)
		u, err := url.Parse(origin)
		if err != nil || u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.String() != origin || strings.ContainsAny(origin, "*\\#%\r\n\t") || strings.HasSuffix(u.Host, ":") || u.Host != strings.ToLower(u.Host) {
			return nil, errors.New("invalid " + metadataCORSEnv + ": expected exact HTTPS origin")
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 || n == 443 || strconv.Itoa(n) != port {
				return nil, errors.New("invalid " + metadataCORSEnv + " port")
			}
		}
		origins[origin] = struct{}{}
	}
	return origins, nil
}

// Only Phase 5a read-only metadata/artwork routes are opted in. Account/SID,
// media grants and all other endpoints retain their existing security policy.
// An allowed GET still goes through the normal API key/permission checks.
func (a *Adapter) handleMetadataCORS(w http.ResponseWriter, r *http.Request) bool {
	if len(a.corsOrigins) == 0 || !metadataCORSPath.MatchString(r.URL.Path) || r.URL.RawPath != "" || strings.Contains(r.URL.EscapedPath(), "%") {
		return false
	}
	w.Header().Add("Vary", "Origin")
	if r.Method != http.MethodGet && r.Method != http.MethodOptions {
		return false
	}
	origins := r.Header.Values("Origin")
	origin := ""
	if len(origins) == 1 {
		origin = origins[0]
	}
	_, allowed := a.corsOrigins[origin]
	if r.Method == http.MethodGet {
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		return false
	}
	w.Header().Add("Vary", "Access-Control-Request-Method")
	w.Header().Add("Vary", "Access-Control-Request-Headers")
	methods := r.Header.Values("Access-Control-Request-Method")
	if !allowed || len(methods) != 1 || methods[0] != http.MethodGet || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.URL.RawQuery) > 4096 {
		fail(w, http.StatusForbidden, "CORS preflight denied")
		return true
	}
	for _, value := range r.Header.Values("Access-Control-Request-Headers") {
		for _, h := range strings.Split(value, ",") {
			switch strings.ToLower(strings.TrimSpace(h)) {
			case "accept", "x-directfin-api-key":
			default:
				fail(w, http.StatusForbidden, "CORS preflight denied")
				return true
			}
		}
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Accept, X-Directfin-API-Key")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}
