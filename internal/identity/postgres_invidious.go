package identity

import (
	"context"
	"database/sql"
	"errors"
)

func readPostgresInvidious(ctx context.Context, tx *sql.Tx, id string) (r invidiousRecord, err error) {
	err = tx.QueryRowContext(ctx, `SELECT allowed,revision,digest FROM directfin_identity_invidious WHERE user_id=$1`, id).Scan(&r.Allowed, &r.Revision, &r.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		return invidiousRecord{}, nil
	}
	if err == nil && !r.valid() {
		err = ErrInvalid
	}
	return
}
func writePostgresInvidious(ctx context.Context, tx *sql.Tx, id string, r invidiousRecord) error {
	if !r.valid() {
		return ErrInvalid
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO directfin_identity_invidious(user_id,allowed,revision,digest) VALUES($1,$2,$3,$4) ON CONFLICT(user_id) DO UPDATE SET allowed=EXCLUDED.allowed,revision=EXCLUDED.revision,digest=EXCLUDED.digest`, id, r.Allowed, r.Revision, r.Digest)
	return err
}
func (s *postgresStore) invidiousCredential(ctx context.Context, a subsonicAccess, op int, digest []byte) (InvidiousCredentialStatus, error) {
	var out InvidiousCredentialStatus
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, a.userID))
	if errors.Is(err, ErrNotFound) {
		return out, ErrUnauthorized
	}
	if err != nil {
		return out, err
	}
	var rec Session
	err = tx.QueryRowContext(ctx, `SELECT user_id,digest,protocol,revision,expires FROM directfin_identity_sessions WHERE user_id=$1 AND digest=$2 FOR UPDATE`, a.userID, a.digest).Scan(&rec.UserID, &rec.Digest, &rec.Protocol, &rec.Revision, &rec.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrUnauthorized
	}
	if err != nil {
		return out, err
	}
	if !a.authorized(u, rec) {
		return out, ErrUnauthorized
	}
	r, err := readPostgresInvidious(ctx, tx, u.ID)
	if err != nil {
		return out, err
	}
	var mask int
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT mask FROM directfin_identity_library_permissions WHERE user_id=$1),15)`, u.ID).Scan(&mask)
	if err != nil {
		return out, err
	}
	if mask < 0 || mask > int(LibraryAll) {
		return out, ErrInvalid
	}
	r, out, err = updateInvidiousCredential(u, r, LibraryPermissions(mask), op, digest)
	if err != nil {
		return InvidiousCredentialStatus{}, err
	}
	if op != invStatus {
		if err = writePostgresInvidious(ctx, tx, u.ID, r); err != nil {
			return InvidiousCredentialStatus{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return InvidiousCredentialStatus{}, err
	}
	return out, nil
}
func (s *postgresStore) invidiousLogin(ctx context.Context, id string) (u User, r invidiousRecord, mask LibraryPermissions, err error) {
	var role string
	var m int
	err = s.db.QueryRowContext(ctx, `SELECT u.id,u.username,u.display_name,u.role,u.disabled,u.password_hash,u.revision,COALESCE(i.allowed,false),COALESCE(i.revision,0),i.digest,COALESCE(lp.mask,15) FROM directfin_identity_users u LEFT JOIN directfin_identity_invidious i ON i.user_id=u.id LEFT JOIN directfin_identity_library_permissions lp ON lp.user_id=u.id WHERE u.id=$1`, id).Scan(&u.ID, &u.Username, &u.DisplayName, &role, &u.Disabled, &u.PasswordHash, &u.Revision, &r.Allowed, &r.Revision, &r.Digest, &m)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return
	}
	u.Role = Role(role)
	if err = validateUser(u); err != nil {
		return
	}
	if m < 0 || m > int(LibraryAll) || !r.valid() {
		err = ErrInvalid
		return
	}
	mask = LibraryPermissions(m)
	return
}
