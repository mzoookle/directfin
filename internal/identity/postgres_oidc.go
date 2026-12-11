package identity

import (
	"context"
	"database/sql"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
)

func oidcConflict(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrConflict
	}
	return err
}
func (s *postgresStore) ByOIDC(ctx context.Context, k OIDCKey) (User, error) {
	if !k.valid() {
		return User{}, ErrInvalid
	}
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=(SELECT user_id FROM directfin_identity_oidc WHERE issuer=$1 AND subject=$2)`, k.Issuer, k.Subject))
}
func insertOIDCLink(ctx context.Context, tx *sql.Tx, k OIDCKey, id string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO directfin_identity_oidc(issuer,subject,user_id) VALUES($1,$2,$3)`, k.Issuer, k.Subject, id)
	return oidcConflict(err)
}
func (s *postgresStore) CreateOIDCUser(ctx context.Context, k OIDCKey, u User) error {
	if !k.valid() || validateUser(u) != nil || u.Revision != 1 || u.PasswordHash != "" || u.Disabled {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_users(id,username,display_name,role,disabled,password_hash,revision) VALUES($1,$2,$3,$4,$5,$6,$7)`, u.ID, u.Username, u.DisplayName, string(u.Role), u.Disabled, u.PasswordHash, u.Revision)
	if err != nil {
		return oidcConflict(err)
	}
	if err = insertOIDCLink(ctx, tx, k, u.ID); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *postgresStore) LinkOIDCUser(ctx context.Context, k OIDCKey, id string) error {
	if !k.valid() || !idPattern.MatchString(id) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, id)); err != nil {
		return err
	}
	if err = insertOIDCLink(ctx, tx, k, id); err != nil {
		return err
	}
	return tx.Commit()
}

var _ OIDCStore = (*postgresStore)(nil)
