package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type postgresStore struct{ db *sql.DB }

// OpenPostgres expects a dedicated database and least-privilege service role.
// The supplied DSN should specify verified TLS for remote databases.
func OpenPostgres(ctx context.Context, dsn string) (Store, error) {
	if dsn == "" {
		return nil, ErrInvalid
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid identity database configuration")
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("identity database unavailable")
	}
	if err = migratePostgres(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("identity schema initialization failed: %w", err)
	}
	return &postgresStore{db}, nil
}
func migratePostgres(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(721421026)`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_schema (singleton boolean PRIMARY KEY CHECK (singleton), version integer NOT NULL)`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_schema(singleton,version) VALUES(true,1) ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, `SELECT version FROM directfin_identity_schema WHERE singleton`).Scan(&version); err != nil {
		return err
	}
	if version != 1 && version != 2 && version != 3 && version != 4 && version != 5 && version != 6 && version != 7 && version != 8 && version != 9 && version != 10 && version != 11 && version != 12 && version != 13 && version != 14 {
		return fmt.Errorf("unsupported identity schema")
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_users (
 id text PRIMARY KEY, username text NOT NULL UNIQUE, display_name text NOT NULL,
 role text NOT NULL CHECK(role IN ('member','admin')), disabled boolean NOT NULL,
 password_hash text NOT NULL, revision bigint NOT NULL CHECK(revision > 0))`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_sessions (
 user_id text NOT NULL REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 digest text NOT NULL, protocol text NOT NULL CHECK(protocol IN ('jellyfin','emby')),
 revision bigint NOT NULL CHECK(revision > 0), expires bigint NOT NULL,
 PRIMARY KEY(user_id,digest))`); err != nil {
		return err
	}
	if version < 3 {
		// Schema v2 used PostgreSQL's default name for this CHECK constraint.
		// Replace it transactionally; existing user/session rows are retained.
		if _, err = tx.ExecContext(ctx, `ALTER TABLE directfin_identity_sessions DROP CONSTRAINT directfin_identity_sessions_protocol_check, ADD CONSTRAINT directfin_identity_sessions_protocol_check CHECK(protocol IN ('jellyfin','emby','web'))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=3 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 4 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_oidc (
 issuer text COLLATE "C" NOT NULL, subject text COLLATE "C" NOT NULL,
 user_id text NOT NULL UNIQUE REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 PRIMARY KEY(issuer,subject))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=4 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 5 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_subsonic (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 encrypted bytea NOT NULL CHECK(octet_length(encrypted)=61))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=5 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 6 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_subsonic_keys (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 digest bytea NOT NULL CHECK(octet_length(digest)=32))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=6 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 7 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_library_permissions (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 mask smallint NOT NULL CHECK(mask BETWEEN 0 AND 15))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=7 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 8 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_invidious (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 allowed boolean NOT NULL, revision bigint NOT NULL,
 digest bytea CHECK ((digest IS NULL AND revision=0) OR (digest IS NOT NULL AND octet_length(digest)=32 AND revision>0)))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=8 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 9 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_invidious_history (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 data bytea NOT NULL CHECK(octet_length(data) BETWEEN 2 AND 32768))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=9 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 10 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_invidious_subscriptions (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 data bytea NOT NULL CHECK(octet_length(data) BETWEEN 2 AND 1048576))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=10 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 11 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_invidious_playlists (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 data bytea NOT NULL CHECK(octet_length(data) BETWEEN 2 AND 4194304))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=11 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 12 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_invidious_progress (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 data bytea NOT NULL CHECK(octet_length(data) BETWEEN 2 AND 524288))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=12 WHERE singleton`); err != nil {
			return err
		}
	}
	if version < 13 {
		if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS directfin_identity_invidious_watch_later (
 user_id text PRIMARY KEY REFERENCES directfin_identity_users(id) ON DELETE CASCADE,
 data bytea NOT NULL CHECK(octet_length(data) BETWEEN 2 AND 4194304))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=13 WHERE singleton`); err != nil {
			return err
		}
	}
	// Prevent a pre-view binary from interpreting tagged IDs as corrupt data.
	if version < 14 {
		if _, err = tx.ExecContext(ctx, `UPDATE directfin_identity_schema SET version=14 WHERE singleton`); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *postgresStore) Close() error { return s.db.Close() }
func (s *postgresStore) Create(ctx context.Context, u User) error {
	if err := validateUser(u); err != nil {
		return err
	}
	if u.Revision != 1 {
		return ErrInvalid
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO directfin_identity_users(id,username,display_name,role,disabled,password_hash,revision) VALUES($1,$2,$3,$4,$5,$6,$7)`, u.ID, u.Username, u.DisplayName, string(u.Role), u.Disabled, u.PasswordHash, u.Revision)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrConflict
	}
	return err
}

const userColumns = `id,username,display_name,role,disabled,password_hash,revision`

func scanUser(row *sql.Row) (User, error) {
	var u User
	var role string
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &role, &u.Disabled, &u.PasswordHash, &u.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.Role = Role(role)
	if err = validateUser(u); err != nil {
		return User{}, err
	}
	return u, nil
}
func (s *postgresStore) ByID(ctx context.Context, id string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1`, id))
}
func (s *postgresStore) ByUsername(ctx context.Context, name string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE username=$1`, NormalizeUsername(name)))
}
func (s *postgresStore) Update(ctx context.Context, u User) (User, error) {
	if err := validateUser(u); err != nil {
		return User{}, err
	}
	updated, err := scanUser(s.db.QueryRowContext(ctx, `UPDATE directfin_identity_users SET display_name=$1,role=$2,disabled=$3,password_hash=$4,revision=revision+1 WHERE id=$5 AND username=$6 AND revision=$7 RETURNING `+userColumns, u.DisplayName, string(u.Role), u.Disabled, u.PasswordHash, u.ID, u.Username, u.Revision))
	if !errors.Is(err, ErrNotFound) {
		return updated, err
	}
	current, e := s.ByID(ctx, u.ID)
	if e != nil {
		return User{}, e
	}
	if current.Username != u.Username {
		return User{}, ErrInvalid
	}
	return User{}, ErrConflict
}
