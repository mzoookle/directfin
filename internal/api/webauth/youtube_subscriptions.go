package webauth

import (
	"context"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"net/http"
	"time"
)

func (h *Handler) YoutubeSubscriptions(r *http.Request, op string, row invidiousaccount.Subscription) ([]invidiousaccount.Subscription, error) {
	if h.invidious == nil {
		return nil, identity.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return h.invidious.WebSubscriptions(ctx, h.readCookie(r, sessionCookie), op, row)
}
