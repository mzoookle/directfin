package identity

import (
	"context"
	"database/sql"
	"errors"
)

func (s *postgresStore) listAccounts(ctx context.Context, after string) (AdminPage, error) {
	var page AdminPage
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,u.username,u.display_name,u.role,u.disabled,u.password_hash<>'',u.revision,COALESCE(lp.mask,15),COALESCE(i.allowed,false) FROM directfin_identity_users u LEFT JOIN directfin_identity_library_permissions lp ON lp.user_id=u.id LEFT JOIN directfin_identity_invidious i ON i.user_id=u.id WHERE u.username COLLATE "C">$1 ORDER BY u.username COLLATE "C" LIMIT $2`, after, AdminPageSize+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var a AdminAccount
		var role string
		var mask int
		if err = rows.Scan(&a.ID, &a.Username, &a.DisplayName, &role, &a.Disabled, &a.PasswordSet, &a.Revision, &mask, &a.RemoteVideo); err != nil {
			return AdminPage{}, err
		}
		a.Role = Role(role)
		if mask < 0 || mask > int(LibraryAll) {
			return AdminPage{}, ErrInvalid
		}
		a.Permissions = LibraryPermissions(mask)
		if a.Role == RoleAdmin {
			a.Permissions = LibraryAll
			a.RemoteVideo = true
		}
		if len(page.Accounts) == AdminPageSize {
			page.Next = page.Accounts[len(page.Accounts)-1].Username
			break
		}
		page.Accounts = append(page.Accounts, a)
	}
	if err = rows.Err(); err != nil {
		return AdminPage{}, err
	}
	return page, nil
}

func (s *postgresStore) mutateMember(ctx context.Context, m adminMutation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Lock the actor and its session against role changes, disabling and logout.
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
	target, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, m.targetID))
	if err != nil {
		return err
	}
	target, err = m.apply(target)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE directfin_identity_users SET disabled=$1,password_hash=$2,revision=$3 WHERE id=$4`, target.Disabled, target.PasswordHash, target.Revision, target.ID)
	if err != nil {
		return err
	}
	if m.action == "disable" || m.action == "revoke" || m.action == "reset" {
		if _, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_subsonic WHERE user_id=$1`, target.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_subsonic_keys WHERE user_id=$1`, target.ID); err != nil {
			return err
		}
	}
	if mask, ok := parseLibraryPermissionAction(m.action); ok {
		if _, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_library_permissions(user_id,mask) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET mask=EXCLUDED.mask`, target.ID, int(mask)); err != nil {
			return err
		}
	}
	if m.action == "remote-video-enable" || m.action == "remote-video-disable" {
		if err := writePostgresInvidious(ctx, tx, target.ID, invidiousRecord{Allowed: m.action == "remote-video-enable"}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
