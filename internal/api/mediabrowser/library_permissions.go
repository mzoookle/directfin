package mediabrowser

import (
	"directfin/internal/identity"
	"directfin/internal/library"
	"net/http"
)

// The normal bearer path and the signed-source/grant path both use this
// boundary. Never fall back to the global index when a policy read fails.
func (s *Adapter) authorizedVideoView(r *http.Request, p identity.Principal) (*library.Store, error) {
	mask, err := s.multiuser.LibraryAccess(r.Context(), p)
	if err != nil {
		return nil, err
	}
	if !mask.Valid() || s.videoViews == nil {
		return nil, identity.ErrInvalid
	}
	return s.videoViews.For(s.Store.Load(), mask.Movies(), mask.TV()), nil
}
