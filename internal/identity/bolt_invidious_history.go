package identity

import (
	"context"
	"encoding/json"
	"errors"
	bolt "go.etcd.io/bbolt"
)

var invidiousHistoryBucket = []byte("invidious_history_v9")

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
		out, err = q.apply(ids, local)
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if q.op == "list" {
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
	if q.op == "list" {
		err = s.db.View(run)
	} else {
		err = s.db.Update(run)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
