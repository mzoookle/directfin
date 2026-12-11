package identity

import (
	"context"
	"strconv"
	"strings"
)

// LibraryPermissions is an allow mask, not a role or a protocol credential.
// Zero explicitly denies every category. Missing records mean LibraryAll.
// All multiuser media dispatchers must enforce this mask.
type LibraryPermissions uint8

const (
	LibraryMovies LibraryPermissions = 1 << iota
	LibraryTV
	LibraryLocalMusic
	LibraryRemoteMusic
	LibraryAll = LibraryMovies | LibraryTV | LibraryLocalMusic | LibraryRemoteMusic
)

func (p LibraryPermissions) Valid() bool       { return p&^LibraryAll == 0 }
func (p LibraryPermissions) Movies() bool      { return p&LibraryMovies != 0 }
func (p LibraryPermissions) TV() bool          { return p&LibraryTV != 0 }
func (p LibraryPermissions) LocalMusic() bool  { return p&LibraryLocalMusic != 0 }
func (p LibraryPermissions) RemoteMusic() bool { return p&LibraryRemoteMusic != 0 }

// LibraryPermissionAction is the canonical internal admin action. Only an
// authenticated administrator may execute it through AdminMemberAction.
func LibraryPermissionAction(p LibraryPermissions) string {
	return "permissions:" + strconv.Itoa(int(p))
}
func parseLibraryPermissionAction(action string) (LibraryPermissions, bool) {
	v, ok := strings.CutPrefix(action, "permissions:")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(v, 10, 8)
	p := LibraryPermissions(n)
	return p, err == nil && p.Valid() && LibraryPermissionAction(p) == action
}

type libraryPermissionStore interface {
	libraryPermissions(context.Context, Principal) (LibraryPermissions, error)
}

// LibraryAccess must be called with a principal obtained from a successful
// server-side authentication, never a principal constructed from request data.
// The store rechecks the current account revision and status in the same read
// as the permissions. Callers must fail closed on any error, not use LibraryAll.
func (s *Service) LibraryAccess(ctx context.Context, p Principal) (LibraryPermissions, error) {
	if !idPattern.MatchString(p.ID) || p.Revision < 1 {
		return 0, ErrUnauthorized
	}
	store, ok := s.store.(libraryPermissionStore)
	if !ok {
		return 0, ErrInvalid
	}
	ctx, done, err := s.beginAuthRead(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	mask, err := store.libraryPermissions(ctx, p)
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if !mask.Valid() {
		return 0, ErrInvalid
	}
	return mask, nil
}
