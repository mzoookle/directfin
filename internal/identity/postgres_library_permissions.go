package identity

import (
	"context"
	"database/sql"
	"errors"
)

func (s *postgresStore) libraryPermissions(ctx context.Context, p Principal) (LibraryPermissions, error) {
	var mask int
	var role string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(lp.mask,15),u.role FROM directfin_identity_users u LEFT JOIN directfin_identity_library_permissions lp ON lp.user_id=u.id WHERE u.id=$1 AND u.revision=$2 AND NOT u.disabled`, p.ID, p.Revision).Scan(&mask, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrUnauthorized
	}
	if err != nil {
		return 0, err
	}
	if mask < 0 || mask > int(LibraryAll) || (Role(role) != RoleAdmin && Role(role) != RoleMember) {
		return 0, ErrInvalid
	}
	if Role(role) == RoleAdmin {
		return LibraryAll, nil
	}
	return LibraryPermissions(mask), nil
}
