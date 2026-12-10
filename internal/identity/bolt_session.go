package identity

import (
	"context"
	"encoding/json"

	bolt "go.etcd.io/bbolt"
)

func (s *boltStore) CreateSession(ctx context.Context, rec Session, now int64) error {
	if !validNewSession(rec, now) {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		u, err := readBoltUser(tx.Bucket(usersBucket), rec.UserID)
		if err != nil {
			return err
		}
		if u.Disabled || u.Revision != rec.Revision {
			return ErrConflict
		}
		b, err := tx.Bucket(sessionsBucket).CreateBucketIfNotExists([]byte(rec.UserID))
		if err != nil {
			return err
		}
		n := 0
		var stale [][]byte
		err = b.ForEach(func(k, v []byte) error {
			var old Session
			if err := json.Unmarshal(v, &old); err != nil {
				return err
			}
			if !validSession(old) || old.UserID != rec.UserID || old.Digest != string(k) {
				return ErrInvalid
			}
			if old.Expires <= now || old.Revision != u.Revision {
				stale = append(stale, append([]byte(nil), k...))
			} else {
				n++
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, key := range stale {
			if err = b.Delete(key); err != nil {
				return err
			}
		}
		if b.Get([]byte(rec.Digest)) != nil {
			return ErrConflict
		}
		if n >= maxSessions {
			return ErrSessionLimit
		}
		raw, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		return b.Put([]byte(rec.Digest), raw)
	})
}
func (s *boltStore) BySession(ctx context.Context, id, digest string) (rec Session, err error) {
	if !idPattern.MatchString(id) || !digestPattern.MatchString(digest) {
		return rec, ErrInvalid
	}
	err = s.db.View(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := tx.Bucket(sessionsBucket).Bucket([]byte(id))
		if b == nil {
			return ErrNotFound
		}
		raw := b.Get([]byte(digest))
		if raw == nil {
			return ErrNotFound
		}
		if err := json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		if !validSession(rec) || rec.UserID != id || rec.Digest != digest {
			return ErrInvalid
		}
		return nil
	})
	return
}
func (s *boltStore) DeleteSession(ctx context.Context, id, digest, protocol string) error {
	if !idPattern.MatchString(id) || !digestPattern.MatchString(digest) || !validProtocol(protocol) {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := tx.Bucket(sessionsBucket).Bucket([]byte(id))
		if b == nil {
			return nil
		}
		raw := b.Get([]byte(digest))
		if raw == nil {
			return nil
		}
		var rec Session
		if err := json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		if !validSession(rec) || rec.UserID != id || rec.Digest != digest {
			return ErrInvalid
		}
		if rec.Protocol != protocol {
			return nil
		}
		return b.Delete([]byte(digest))
	})
}
