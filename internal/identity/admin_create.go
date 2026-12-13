package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	bolt "go.etcd.io/bbolt"
)

// Account creation is a separate capability; the base Store contract stays unchanged.
type adminCreateStore interface {
	createMember(context.Context, adminMutation, User, LibraryPermissions) error
}

// AdminCreateMember creates only local member accounts. The operator remains
// responsible for administrator roles. The actor is checked again inside the
// same transaction that inserts the account and its initial permissions.
func (s *Service) AdminCreateMember(ctx context.Context, token, username, displayName, password string, mask LibraryPermissions) error {
	p, err := s.adminSession(ctx, token)
	if err != nil {
		return err
	}
	store, ok := s.store.(adminCreateStore)
	if !ok || !mask.Valid() || len(username) > 64 || len(password) < 12 || len(password) > maxPasswordBytes || strings.ContainsAny(password, "\r\n\x00") {
		return ErrInvalid
	}
	username = NormalizeUsername(username)
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = username
	}
	u, err := NewUser(username, displayName, RoleMember)
	if err != nil {
		return err
	}
	if !s.admit() {
		return ErrBusy
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return ErrBusy
	}
	u.PasswordHash, err = HashPassword(password)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	_, digest, ok := parseToken(token)
	if !ok {
		return ErrUnauthorized
	}
	m := adminMutation{actorID: p.ID, actorRevision: p.Revision, digest: digest, now: s.now().Unix()}
	return store.createMember(ctx, m, u, mask)
}

func validNewMember(u User, mask LibraryPermissions) bool {
	return u.Role == RoleMember && !u.Disabled && u.Revision == 1 && u.PasswordHash != "" && validateUser(u) == nil && mask.Valid()
}

func (s *boltStore) createMember(ctx context.Context, m adminMutation, u User, mask LibraryPermissions) error {
	if !validNewMember(u, mask) {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		users, names := tx.Bucket(usersBucket), tx.Bucket(namesBucket)
		actor, err := readBoltUser(users, m.actorID)
		if errors.Is(err, ErrNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		sessions := tx.Bucket(sessionsBucket).Bucket([]byte(m.actorID))
		if sessions == nil {
			return ErrUnauthorized
		}
		raw := sessions.Get([]byte(m.digest))
		if raw == nil {
			return ErrUnauthorized
		}
		var rec Session
		if err = json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		if !m.authorized(actor, rec) {
			return ErrUnauthorized
		}
		if users.Get([]byte(u.ID)) != nil || names.Get([]byte(u.Username)) != nil {
			return ErrConflict
		}
		if err = writeBoltUser(users, u); err != nil {
			return err
		}
		if err = names.Put([]byte(u.Username), []byte(u.ID)); err != nil {
			return err
		}
		permissions := tx.Bucket(libraryPermissionsBucket)
		if permissions == nil {
			return ErrInvalid
		}
		return permissions.Put([]byte(u.ID), []byte{byte(mask)})
	})
}

func (s *postgresStore) createMember(ctx context.Context, m adminMutation, u User, mask LibraryPermissions) error {
	if !validNewMember(u, mask) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	actor, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, m.actorID))
	if errors.Is(err, ErrNotFound) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	var rec Session
	err = tx.QueryRowContext(ctx, `SELECT user_id,digest,protocol,revision,expires FROM directfin_identity_sessions WHERE user_id=$1 AND digest=$2 FOR UPDATE`, m.actorID, m.digest).Scan(&rec.UserID, &rec.Digest, &rec.Protocol, &rec.Revision, &rec.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if !m.authorized(actor, rec) {
		return ErrUnauthorized
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_users(id,username,display_name,role,disabled,password_hash,revision) VALUES($1,$2,$3,$4,$5,$6,$7)`, u.ID, u.Username, u.DisplayName, string(u.Role), u.Disabled, u.PasswordHash, u.Revision)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_library_permissions(user_id,mask) VALUES($1,$2)`, u.ID, int(mask)); err != nil {
		return err
	}
	return tx.Commit()
}
