package webauth

import (
	"context"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"net/http"
	"time"
)

// YoutubeHistory uses the current browser cookie, never a client-supplied user ID.
func (h *Handler) YoutubeHistory(r *http.Request, op, id, view string) ([]string, error) {
	if h.invidious == nil {
		return nil, identity.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return h.invidious.WebHistoryForView(ctx, h.readCookie(r, sessionCookie), op, id, view)
}

// Reuse the existing exact-origin and double-submit CSRF checks for mutations.
func (h *Handler) YoutubeHistoryForm(w http.ResponseWriter, r *http.Request) bool {
	return h.form(w, r)
}

// YoutubeProgress authenticates exclusively with the existing browser session.
func (h *Handler) YoutubeProgress(r *http.Request, op, id string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
	if h.invidious == nil {
		return invidiousaccount.Progress{}, identity.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return h.invidious.WebProgress(ctx, h.readCookie(r, sessionCookie), op, id, p)
}
