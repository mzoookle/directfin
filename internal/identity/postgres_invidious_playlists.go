package identity

import (
	"context"
	"database/sql"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"errors"
)

func (s *postgresStore) invidiousPlaylists(ctx context.Context, q invidiousPlaylistRequest) ([]invidiousaccount.Playlist, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Match the credential/admin writer lock order. No mutation can race a
	// credential rotation or revision change after admission to this transaction.
	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM directfin_identity_users WHERE id=$1 FOR UPDATE`, q.id))
	if errors.Is(err, ErrNotFound) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if q.web != nil {
		var rec Session
		err = tx.QueryRowContext(ctx, `SELECT user_id,digest,protocol,revision,expires FROM directfin_identity_sessions WHERE user_id=$1 AND digest=$2 FOR UPDATE`, q.id, q.web.digest).Scan(&rec.UserID, &rec.Digest, &rec.Protocol, &rec.Revision, &rec.Expires)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		if err != nil {
			return nil, err
		}
		if !q.web.authorized(u, rec) {
			return nil, ErrUnauthorized
		}
	}
	r, err := readPostgresInvidious(ctx, tx, q.id)
	if err != nil {
		return nil, err
	}
	var mask int
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT mask FROM directfin_identity_library_permissions WHERE user_id=$1),15)`, q.id).Scan(&mask)
	if err != nil {
		return nil, err
	}
	if mask < 0 || mask > int(LibraryAll) {
		return nil, ErrInvalid
	}
	local, err := q.access(u, r, LibraryPermissions(mask))
	if err != nil {
		return nil, err
	}
	// Select fixed SQL statements; no HTTP input is used in SQL construction.
	selectSQL := `SELECT data FROM directfin_identity_invidious_playlists WHERE user_id=$1`
	deleteSQL := `DELETE FROM directfin_identity_invidious_playlists WHERE user_id=$1`
	upsertSQL := `INSERT INTO directfin_identity_invidious_playlists(user_id,data) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET data=EXCLUDED.data`
	if q.change.WatchLater {
		selectSQL = `SELECT data FROM directfin_identity_invidious_watch_later WHERE user_id=$1`
		deleteSQL = `DELETE FROM directfin_identity_invidious_watch_later WHERE user_id=$1`
		upsertSQL = `INSERT INTO directfin_identity_invidious_watch_later(user_id,data) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET data=EXCLUDED.data`
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, selectSQL, q.id).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	ids, err := decodeInvidiousPlaylists(raw)
	if err != nil {
		return nil, err
	}
	stored, out, err := q.apply(ids, local)
	if err != nil {
		return nil, err
	}
	if !q.readOnly() {
		if len(stored) == 0 {
			_, err = tx.ExecContext(ctx, deleteSQL, q.id)
		} else {
			raw, err = json.Marshal(stored)
			if err != nil {
				return nil, err
			}
			if len(raw) > invidiousaccount.PlaylistBytes {
				return nil, ErrConflict
			}
			_, err = tx.ExecContext(ctx, upsertSQL, q.id, raw)
		}
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
