package identity

import (
	"context"
	"encoding/json"
	"errors"
	bolt "go.etcd.io/bbolt"
)

var invidiousHistoryBucket = []byte("invidious_history_v9")
var invidiousProgressBucket = []byte("invidious_progress_v12")

func (s *boltStore) invidiousHistory(ctx context.Context, q invidiousHistoryRequest) (out []string, err error) {
	run := func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		u, err := readBoltUser(tx.Bucket(usersBucket), q.id)
		if errors.Is(err, ErrNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if q.web != nil {
			sessions := tx.Bucket(sessionsBucket).Bucket([]byte(q.id))
			if sessions == nil {
				return ErrUnauthorized
			}
			raw := sessions.Get([]byte(q.web.digest))
			if raw == nil {
				return ErrUnauthorized
			}
			var rec Session
			if err = json.Unmarshal(raw, &rec); err != nil {
				return err
			}
			if !q.web.authorized(u, rec) {
				return ErrUnauthorized
			}
		}
		r, err := readBoltInvidious(tx.Bucket(invidiousBucket), q.id)
		if err != nil {
			return err
		}
		mask, err := readLibraryPermissions(tx.Bucket(libraryPermissionsBucket), q.id)
		if err != nil {
			return err
		}
		local, err := q.access(u, r, mask)
		if err != nil {
			return err
		}
		b := tx.Bucket(invidiousHistoryBucket)
		if b == nil {
			return ErrInvalid
		}
		ids, err := decodeInvidiousHistory(b.Get([]byte(q.id)))
		if err != nil {
			return err
		}
		if q.op == "list" {
			out, err = q.apply(ids, local)
			return err
		}
		pb := tx.Bucket(invidiousProgressBucket)
		if pb == nil {
			return ErrInvalid
		}
		m, err := decodeProgress(pb.Get([]byte(q.id)))
		if err != nil {
			return err
		}
		var changed bool
		out, changed, err = q.applyWithProgress(ids, local, m)
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if changed {
			if len(m) == 0 {
				if err = pb.Delete([]byte(q.id)); err != nil {
					return err
				}
			} else {
				raw, e := json.Marshal(m)
				if e != nil {
					return e
				}
				if len(raw) > progressBytes {
					return ErrInvalid
				}
				if err = pb.Put([]byte(q.id), raw); err != nil {
					return err
				}
			}
		}
		if q.op == "progress-get" || q.op == "progress-put" {
			return nil
		}
		if len(out) == 0 {
			return b.Delete([]byte(q.id))
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if len(raw) > invidiousHistoryBytes {
			return ErrInvalid
		}
		return b.Put([]byte(q.id), raw)
	}
	if q.op == "list" || q.op == "progress-get" {
		err = s.db.View(run)
	} else {
		err = s.db.Update(run)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
