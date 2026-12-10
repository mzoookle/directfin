package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
)

func oidcBoltKey(k OIDCKey) []byte { return []byte(k.Issuer + "\x00" + k.Subject) }

func (s *boltStore) ByOIDC(ctx context.Context, k OIDCKey) (u User, err error) {
	if !k.valid() {
		return User{}, ErrInvalid
	}
	err = s.db.View(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := oidcBoltKey(k)
		id := tx.Bucket(oidcLinksBucket).Get(key)
		if id == nil {
			return ErrNotFound
		}
		if string(tx.Bucket(oidcUsersBucket).Get(id)) != string(key) {
			return ErrInvalid
		}
		u, err = readBoltUser(tx.Bucket(usersBucket), string(id))
		return err
	})
	return
}
func putOIDCLink(tx *bolt.Tx, k OIDCKey, id string) error {
	links, users := tx.Bucket(oidcLinksBucket), tx.Bucket(oidcUsersBucket)
	key := oidcBoltKey(k)
	if links.Get(key) != nil || users.Get([]byte(id)) != nil {
		return ErrConflict
	}
	if err := links.Put(key, []byte(id)); err != nil {
		return err
	}
	return users.Put([]byte(id), key)
}
func (s *boltStore) CreateOIDCUser(ctx context.Context, k OIDCKey, u User) error {
	if !k.valid() || validateUser(u) != nil || u.Revision != 1 || u.PasswordHash != "" || u.Disabled {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, n := tx.Bucket(usersBucket), tx.Bucket(namesBucket)
		if b.Get([]byte(u.ID)) != nil || n.Get([]byte(u.Username)) != nil {
			return ErrConflict
		}
		if err := putOIDCLink(tx, k, u.ID); err != nil {
			return err
		}
		if err := writeBoltUser(b, u); err != nil {
			return err
		}
		return n.Put([]byte(u.Username), []byte(u.ID))
	})
}
func (s *boltStore) LinkOIDCUser(ctx context.Context, k OIDCKey, id string) error {
	if !k.valid() || !idPattern.MatchString(id) {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := readBoltUser(tx.Bucket(usersBucket), id); err != nil {
			return err
		}
		return putOIDCLink(tx, k, id)
	})
}

var _ OIDCStore = (*boltStore)(nil)
