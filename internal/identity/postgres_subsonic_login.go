package identity

import (
	"context"
	"database/sql"
	"errors"
)

func (s *postgresStore) subsonicLogin(ctx context.Context, username, id string) (u User, encrypted, digest []byte, err error) {
	var role string
	query := `SELECT u.id,u.username,u.display_name,u.role,u.disabled,u.password_hash,u.revision,c.encrypted,k.digest FROM directfin_identity_users u LEFT JOIN directfin_identity_subsonic c ON c.user_id=u.id LEFT JOIN directfin_identity_subsonic_keys k ON k.user_id=u.id WHERE `
	arg := id
	if id == "" {
		query += `u.username=$1`
		arg = username
	} else {
		query += `u.id=$1`
	}
	err = s.db.QueryRowContext(ctx, query, arg).Scan(&u.ID, &u.Username, &u.DisplayName, &role, &u.Disabled, &u.PasswordHash, &u.Revision, &encrypted, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, nil, nil, ErrNotFound
	}
	if err != nil {
		return User{}, nil, nil, err
	}
	u.Role = Role(role)
	if err = validateUser(u); err != nil {
		return User{}, nil, nil, err
	}
	if encrypted != nil && !validSubsonicRecord(encrypted) || digest != nil && len(digest) != 32 {
		return User{}, nil, nil, ErrInvalid
	}
	return
}
