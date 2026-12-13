package identity

import (
	"context"
	"encoding/json"
	"errors"
	bolt "go.etcd.io/bbolt"
)

var invidiousBucket = []byte("invidious_credentials_v8")

func readBoltInvidious(b *bolt.Bucket, id string) (r invidiousRecord, err error) {
	if b == nil {
		return r, ErrInvalid
	}
	raw := b.Get([]byte(id))
	if raw == nil {
		return r, nil
	}
	if err = json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	if !r.valid() {
		return r, ErrInvalid
	}
	return r, nil
}
func writeBoltInvidious(b *bolt.Bucket, id string, r invidiousRecord) error {
	if b == nil || !r.valid() {
		return ErrInvalid
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return b.Put([]byte(id), raw)
}
func (s *boltStore) invidiousCredential(ctx context.Context, a subsonicAccess, op int, digest []byte) (out InvidiousCredentialStatus, err error) {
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
		b := tx.Bucket(invidiousBucket)
		r, err := readBoltInvidious(b, u.ID)
		if err != nil {
			return err
		}
		mask, err := readLibraryPermissions(tx.Bucket(libraryPermissionsBucket), u.ID)
		if err != nil {
			return err
		}
		r, out, err = updateInvidiousCredential(u, r, mask, op, digest)
		if err != nil {
			return err
		}
		if op == invStatus {
			return nil
		}
		return writeBoltInvidious(b, u.ID, r)
	}
	if op == invStatus {
		err = s.db.View(run)
	} else {
		err = s.db.Update(run)
	}
	if err != nil {
		return InvidiousCredentialStatus{}, err
	}
	return
}
func (s *boltStore) invidiousLogin(ctx context.Context, id string) (u User, r invidiousRecord, mask LibraryPermissions, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var e error
		u, e = readBoltUser(tx.Bucket(usersBucket), id)
		if e != nil {
			return e
		}
		r, e = readBoltInvidious(tx.Bucket(invidiousBucket), id)
		if e != nil {
			return e
		}
		mask, e = readLibraryPermissions(tx.Bucket(libraryPermissionsBucket), id)
		return e
	})
	return
}
