package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
)

func (s *boltStore) subsonicLogin(ctx context.Context, username, id string) (u User, encrypted, digest []byte, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if id == "" {
			id = string(tx.Bucket(namesBucket).Get([]byte(username)))
			if id == "" {
				return ErrNotFound
			}
		}
		var e error
		u, e = readBoltUser(tx.Bucket(usersBucket), id)
		if e != nil {
			return e
		}
		b, k := tx.Bucket(subsonicBucket), tx.Bucket(subsonicKeysBucket)
		if b == nil || k == nil {
			return ErrInvalid
		}
		encrypted = append([]byte(nil), b.Get([]byte(id))...)
		digest = append([]byte(nil), k.Get([]byte(id))...)
		if encrypted != nil && !validSubsonicRecord(encrypted) || digest != nil && len(digest) != 32 {
			return ErrInvalid
		}
		return nil
	})
	return
}
