package subsonic

import "net/http"

// handleCORS applies the configured origin to all responses, including errors
// and partial audio responses. Only a matching OPTIONS request is handled here;
// normal requests must still pass the adapter's existing authentication checks.
func handleCORS(w http.ResponseWriter, r *http.Request, origin string) bool {
	if origin == "" {
		return false
	}
	w.Header().Add("Vary", "Origin")
	if r.Header.Get("Origin") != origin {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Range")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
