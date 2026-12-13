package webauth

import (
	"context"
	"directfin/internal/identity"
	"net/http"
	"time"
)

// YoutubeAccess uses the existing transactional Web-session credential status
// check, but only requires Allowed, not Configured. No API key is minted or read.
func (h *Handler) YoutubeAccess(r *http.Request) (bool, error) {
	if h.invidious == nil {
		return false, identity.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	status, err := h.invidious.Status(ctx, h.readCookie(r, sessionCookie))
	return err == nil && status.Allowed, err
}
