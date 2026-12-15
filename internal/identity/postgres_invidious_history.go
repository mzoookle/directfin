package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (s *postgresStore) invidiousHistory(ctx context.Context, q invidiousHistoryRequest) ([]string, error) {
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
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT data FROM directfin_identity_invidious_history WHERE user_id=$1`, q.id).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	ids, err := decodeInvidiousHistory(raw)
	if err != nil {
		return nil, err
	}
	if q.op == "list" {
		out, err := q.apply(ids, local)
		if err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return out, nil
	}
	var progressRaw []byte
	err = tx.QueryRowContext(ctx, `SELECT data FROM directfin_identity_invidious_progress WHERE user_id=$1`, q.id).Scan(&progressRaw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	m, err := decodeProgress(progressRaw)
	if err != nil {
		return nil, err
	}
	out, changed, err := q.applyWithProgress(ids, local, m)
	if err != nil {
		return nil, err
	}
	if changed {
		if len(m) == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_invidious_progress WHERE user_id=$1`, q.id)
		} else {
			var data []byte
			data, err = json.Marshal(m)
			if err != nil {
				return nil, err
			}
			if len(data) > progressBytes {
				return nil, ErrInvalid
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_invidious_progress(user_id,data) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET data=EXCLUDED.data`, q.id, data)
		}
		if err != nil {
			return nil, err
		}
	}
	if q.op != "progress-get" && q.op != "progress-put" {
		if len(out) == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM directfin_identity_invidious_history WHERE user_id=$1`, q.id)
		} else {
			raw, err = json.Marshal(out)
			if err != nil {
				return nil, err
			}
			if len(raw) > invidiousHistoryBytes {
				return nil, ErrInvalid
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO directfin_identity_invidious_history(user_id,data) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET data=EXCLUDED.data`, q.id, raw)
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
