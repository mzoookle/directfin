package identity

import (
	"context"
	"database/sql"
	"errors"
)

func (s *postgresStore) subsonicCredential(ctx context.Context, a subsonicAccess, op int, encrypted []byte) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Lock in the same order as session issuance and administrator mutations.
	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, a.userID))
	if errors.Is(err, ErrNotFound) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	var rec Session
	err = tx.QueryRowContext(ctx, `SELECT user_id,digest,protocol,revision,expires FROM directfin_identity_sessions WHERE user_id=$1 AND digest=$2 FOR UPDATE`, a.userID, a.digest).Scan(&rec.UserID, &rec.Digest, &rec.Protocol, &rec.Revision, &rec.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if !a.authorized(u, rec) {
		return nil, ErrUnauthorized
	}
	var out []byte
	switch op {
	case subsonicKeyStatus:
		err = tx.QueryRowContext(ctx, `SELECT digest FROM directfin_identity_subsonic_keys WHERE user_id=$1`, a.userID).Scan(&out)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		} else if err == nil && len(out) != 32 {
			return nil, ErrInvalid
		}
	case subsonicKeyRotate:
		if len(encrypted) != 32 {
			return nil, ErrInvalid
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_subsonic_keys(user_id,digest) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET digest=EXCLUDED.digest`, a.userID, encrypted)
	case subsonicKeyRevoke:
		_, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_subsonic_keys WHERE user_id=$1`, a.userID)
	case subsonicStatus:
		err = tx.QueryRowContext(ctx, `SELECT encrypted FROM directfin_identity_subsonic WHERE user_id=$1`, a.userID).Scan(&out)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		} else if err == nil && !validSubsonicRecord(out) {
			return nil, ErrInvalid
		}
	case subsonicRotate:
		if !validSubsonicRecord(encrypted) {
			return nil, ErrInvalid
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_subsonic(user_id,encrypted) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET encrypted=EXCLUDED.encrypted`, a.userID, encrypted)
	case subsonicRevoke:
		_, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_subsonic WHERE user_id=$1`, a.userID)
	default:
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
