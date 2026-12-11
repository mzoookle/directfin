package webauth

import (
	"directfin/internal/identity"
	"net/http"
)

// EnableCastProfile is startup-only, after EnableProfile.
func (h *Handler) EnableCastProfile(base string) {
	if h.profile != nil {
		h.profile.castBase = base
	}
}

// IssueCastGrant never exports the browser token to the media adapter.
// The signer independently resolves the cookie session and current policy.
func (h *Handler) IssueCastGrant(r *http.Request, grants *identity.CastGrants, resource identity.CastResource) (string, error) {
	if grants == nil {
		return "", identity.ErrInvalid
	}
	return grants.Issue(r.Context(), h.readCookie(r, sessionCookie), resource)
}
