package identity

import "context"

// LibraryAccess uses the same policy read as other protocols after successful
// music authentication. It does not reintroduce a shared account credential.
func (s *SubsonicCredentials) LibraryAccess(ctx context.Context, p Principal) (LibraryPermissions, error) {
	if s == nil || s.service == nil {
		return 0, ErrInvalid
	}
	return s.service.LibraryAccess(ctx, p)
}
