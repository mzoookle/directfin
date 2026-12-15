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

var signedMediaCORSQuery = regexp.MustCompile(`^df=[A-Za-z0-9_-]+$`)

var metadataCORSPath = regexp.MustCompile(`^/(api/v1/(stats|search|videos/[A-Za-z0-9_-]{11}|captions/[A-Za-z0-9_-]{11}|sponsorblock/[A-Za-z0-9_-]{11})|api/manifest/dash/id/[A-Za-z0-9_-]{11}|vi/[A-Za-z0-9_-]{11}/mqdefault\.jpg)$`)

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

// Browser metadata and static DASH manifests require the existing API key.
// Signed remote media uses only the existing grant validation path.
// Account/SID endpoints retain their existing security policy.
func (a *Adapter) handleMetadataCORS(w http.ResponseWriter, r *http.Request) bool {
	media := r.URL.Path == "/videoplayback" && len(r.URL.RawQuery) <= 16003 && signedMediaCORSQuery.MatchString(r.URL.RawQuery)
	if len(a.corsOrigins) == 0 || (!media && !metadataCORSPath.MatchString(r.URL.Path)) || r.URL.RawPath != "" || strings.Contains(r.URL.EscapedPath(), "%") {
		return false
	}
	w.Header().Add("Vary", "Origin")
	if r.Method != http.MethodGet && r.Method != http.MethodOptions && !(media && r.Method == http.MethodHead) {
		return false
	}
	origins := r.Header.Values("Origin")
	origin := ""
	if len(origins) == 1 {
		origin = origins[0]
	}
	_, allowed := a.corsOrigins[origin]
	if r.Method == http.MethodGet || (media && r.Method == http.MethodHead) {
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			if media {
				w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
			}
		}
		return false
	}
	w.Header().Add("Vary", "Access-Control-Request-Method")
	w.Header().Add("Vary", "Access-Control-Request-Headers")
	methods := r.Header.Values("Access-Control-Request-Method")
	maxQuery := 4096
	if media {
		maxQuery = 17000
	}
	if !allowed || len(methods) != 1 || (methods[0] != http.MethodGet && !(media && methods[0] == http.MethodHead)) || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.URL.RawQuery) > maxQuery {
		fail(w, http.StatusForbidden, "CORS preflight denied")
		return true
	}
	for _, value := range r.Header.Values("Access-Control-Request-Headers") {
		for _, h := range strings.Split(value, ",") {
			header := strings.ToLower(strings.TrimSpace(h))
			if header != "accept" && !(media && header == "range") && !(!media && header == "x-directfin-api-key") {
				fail(w, http.StatusForbidden, "CORS preflight denied")
				return true
			}
		}
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	if media {
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, Range")
	} else {
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, X-Directfin-API-Key")
	}
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}
