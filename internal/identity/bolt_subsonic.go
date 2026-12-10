package identity

import (
	"context"
	"encoding/json"
	"errors"

	bolt "go.etcd.io/bbolt"
)

var subsonicBucket = []byte("subsonic_credentials_v5")
var subsonicKeysBucket = []byte("subsonic_keys_v6")

func (s *boltStore) subsonicCredential(ctx context.Context, a subsonicAccess, op int, encrypted []byte) (out []byte, err error) {
	run := func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		u, err := readBoltUser(tx.Bucket(usersBucket), a.userID)
		if errors.Is(err, ErrNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		sessions := tx.Bucket(sessionsBucket).Bucket([]byte(a.userID))
		if sessions == nil {
			return ErrUnauthorized
		}
		raw := sessions.Get([]byte(a.digest))
		if raw == nil {
			return ErrUnauthorized
		}
		var rec Session
		if err = json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		if !a.authorized(u, rec) {
			return ErrUnauthorized
		}
		b := tx.Bucket(subsonicBucket)
		if b == nil {
			return ErrInvalid
		}
		switch op {
		case subsonicKeyStatus, subsonicKeyRotate, subsonicKeyRevoke:
			keys := tx.Bucket(subsonicKeysBucket)
			if keys == nil {
				return ErrInvalid
			}
			switch op {
			case subsonicKeyStatus:
				if v := keys.Get([]byte(a.userID)); v != nil {
					if len(v) != 32 {
						return ErrInvalid
					}
					out = append([]byte(nil), v...)
				}
				return nil
			case subsonicKeyRotate:
				if len(encrypted) != 32 {
					return ErrInvalid
				}
				return keys.Put([]byte(a.userID), encrypted)
			default:
				return keys.Delete([]byte(a.userID))
			}
		case subsonicStatus:
			if v := b.Get([]byte(a.userID)); v != nil {
				if !validSubsonicRecord(v) {
					return ErrInvalid
				}
				out = append([]byte(nil), v...)
			}
			return nil
		case subsonicRotate:
			if !validSubsonicRecord(encrypted) {
				return ErrInvalid
			}
			return b.Put([]byte(a.userID), encrypted)
		case subsonicRevoke:
			return b.Delete([]byte(a.userID))
		default:
			return ErrInvalid
		}
	}
	if op == subsonicStatus || op == subsonicKeyStatus {
		err = s.db.View(run)
	} else {
		err = s.db.Update(run)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
