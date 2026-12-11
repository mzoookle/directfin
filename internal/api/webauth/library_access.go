package webauth

import (
	"context"
	"directfin/internal/identity"
)

// LibraryAccess must receive a principal returned by ResolveRequest. Production
// handlers use identity.Service; an unavailable policy backend fails closed.
func (h *Handler) LibraryAccess(ctx context.Context, p identity.Principal) (identity.LibraryPermissions, error) {
	s, ok := h.service.(interface {
		LibraryAccess(context.Context, identity.Principal) (identity.LibraryPermissions, error)
	})
	if !ok {
		return 0, identity.ErrInvalid
	}
	return s.LibraryAccess(ctx, p)
}
