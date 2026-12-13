package webauth

import (
	"context"
	"directfin/internal/identity"
	"net/http"
	"time"
)

// YoutubeHistory uses the current browser cookie, never a client-supplied user ID.
func (h *Handler) YoutubeHistory(r *http.Request, op, id string) ([]string, error) {
	if h.invidious == nil {
		return nil, identity.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return h.invidious.WebHistory(ctx, h.readCookie(r, sessionCookie), op, id)
}

// Reuse the existing exact-origin and double-submit CSRF checks for mutations.
func (h *Handler) YoutubeHistoryForm(w http.ResponseWriter, r *http.Request) bool {
	return h.form(w, r)
}
