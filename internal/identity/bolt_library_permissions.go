package identity

import (
	"context"
	"errors"

	bolt "go.etcd.io/bbolt"
)

var libraryPermissionsBucket = []byte("library_permissions_v7")

func readLibraryPermissions(b *bolt.Bucket, id string) (LibraryPermissions, error) {
	if b == nil {
		return 0, ErrInvalid
	}
	raw := b.Get([]byte(id))
	if raw == nil {
		return LibraryAll, nil
	}
	if len(raw) != 1 {
		return 0, ErrInvalid
	}
	p := LibraryPermissions(raw[0])
	if !p.Valid() {
		return 0, ErrInvalid
	}
	return p, nil
}

func (s *boltStore) libraryPermissions(ctx context.Context, p Principal) (mask LibraryPermissions, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		u, err := readBoltUser(tx.Bucket(usersBucket), p.ID)
		if errors.Is(err, ErrNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if u.Disabled || u.Revision != p.Revision {
			return ErrUnauthorized
		}
		mask, err = readLibraryPermissions(tx.Bucket(libraryPermissionsBucket), u.ID)
		if err != nil {
			return err
		}
		if u.Role == RoleAdmin {
			mask = LibraryAll
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return mask, nil
}
