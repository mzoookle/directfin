package webauth

import (
	"net/http"
	"strings"
)

// The origin is validated at construction, never taken from request headers.
func (h *Handler) insecureHTTP() bool { return strings.HasPrefix(h.origin, "http://") }

// HTTP cookies cannot use the __Host- prefix. Keep separate names so a
// development cookie never shadows the normal HTTPS cookie automatically.
func (h *Handler) cookieName(name string) string {
	if h.insecureHTTP() {
		return "directfin-dev-" + strings.TrimPrefix(name, "__Host-directfin-")
	}
	return name
}
func (h *Handler) readCookie(r *http.Request, name string) string {
	return uniqueCookie(r, h.cookieName(name))
}
