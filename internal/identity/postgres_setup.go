package identity

import (
	"context"
	"database/sql"
)

func (s *postgresStore) setupAvailable(ctx context.Context) (bool, error) {
	var available bool
	err := s.db.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM directfin_identity_users)`).Scan(&available)
	return available, err
}

func (s *postgresStore) createFirstAdmin(ctx context.Context, u User) error {
	if !validFirstAdmin(u) {
		return ErrInvalid
	}
	// SHARE ROW EXCLUSIVE conflicts with ordinary INSERT's ROW EXCLUSIVE lock
	// (including CLI and OIDC provisioning), and with another setup transaction.
	// READ COMMITTED ensures the emptiness query sees inserts that committed
	// while waiting for the table lock. Hashing is done before taking this lock.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE directfin_identity_users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var available bool
	if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM directfin_identity_users)`).Scan(&available); err != nil {
		return err
	}
	if !available {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO directfin_identity_users(id,username,display_name,role,disabled,password_hash,revision) VALUES($1,$2,$3,$4,$5,$6,$7)`, u.ID, u.Username, u.DisplayName, string(u.Role), u.Disabled, u.PasswordHash, u.Revision); err != nil {
		return oidcConflict(err)
	}
	return tx.Commit()
}

var _ setupStore = (*postgresStore)(nil)
