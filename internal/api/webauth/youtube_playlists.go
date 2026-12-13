package webauth

import (
	"context"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"net/http"
	"time"
)

func (h *Handler) YoutubePlaylists(r *http.Request, change invidiousaccount.PlaylistChange) ([]invidiousaccount.Playlist, error) {
	if h.invidious == nil {
		return nil, identity.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return h.invidious.WebPlaylists(ctx, h.readCookie(r, sessionCookie), change)
}
