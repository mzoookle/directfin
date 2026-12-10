package identity

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

func (s *postgresStore) CreateSession(ctx context.Context, rec Session, now int64) error {
	if !validNewSession(rec, now) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize issuance and account updates for this user, including across processes.
	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, rec.UserID))
	if err != nil {
		return err
	}
	if u.Disabled || u.Revision != rec.Revision {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_sessions WHERE user_id=$1 AND (expires<=$2 OR revision<>$3)`, rec.UserID, now, u.Revision); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM directfin_identity_sessions WHERE user_id=$1`, rec.UserID).Scan(&count); err != nil {
		return err
	}
	if count >= maxSessions {
		return ErrSessionLimit
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_sessions(user_id,digest,protocol,revision,expires) VALUES($1,$2,$3,$4,$5)`, rec.UserID, rec.Digest, rec.Protocol, rec.Revision, rec.Expires)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *postgresStore) BySession(ctx context.Context, id, digest string) (Session, error) {
	var rec Session
	if !idPattern.MatchString(id) || !digestPattern.MatchString(digest) {
		return rec, ErrInvalid
	}
	err := s.db.QueryRowContext(ctx, `SELECT user_id,digest,protocol,revision,expires FROM directfin_identity_sessions WHERE user_id=$1 AND digest=$2`, id, digest).Scan(&rec.UserID, &rec.Digest, &rec.Protocol, &rec.Revision, &rec.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, ErrNotFound
	}
	if err != nil {
		return rec, err
	}
	if !validSession(rec) || rec.UserID != id || rec.Digest != digest {
		return Session{}, ErrInvalid
	}
	return rec, nil
}
func (s *postgresStore) DeleteSession(ctx context.Context, id, digest, protocol string) error {
	if !idPattern.MatchString(id) || !digestPattern.MatchString(digest) || !validProtocol(protocol) {
		return ErrInvalid
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM directfin_identity_sessions WHERE user_id=$1 AND digest=$2 AND protocol=$3`, id, digest, protocol)
	return err
}
