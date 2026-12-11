package webauth

import "net/http"

// LibraryFormToken prepares the existing CSRF cookie for the sign-out form.
// Call only after the browser session and library policy have been verified.
// This is not an authentication credential or an additional public endpoint.
func (h *Handler) LibraryFormToken(w http.ResponseWriter, r *http.Request) (string, error) {
	return h.csrf(w, r)
}
