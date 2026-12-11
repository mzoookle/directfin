package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
)

// Check both indexes, never treat missing/corrupt storage as a new database.
func boltSetupAvailable(tx *bolt.Tx) (bool, error) {
	b, n := tx.Bucket(usersBucket), tx.Bucket(namesBucket)
	if b == nil || n == nil {
		return false, ErrInvalid
	}
	k, _ := b.Cursor().First()
	name, _ := n.Cursor().First()
	return k == nil && name == nil, nil
}

func (s *boltStore) setupAvailable(ctx context.Context) (available bool, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		available, err = boltSetupAvailable(tx)
		return err
	})
	return
}

func (s *boltStore) createFirstAdmin(ctx context.Context, u User) error {
	if !validFirstAdmin(u) {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		available, err := boltSetupAvailable(tx)
		if err != nil {
			return err
		}
		if !available {
			return ErrConflict
		}
		if err := writeBoltUser(tx.Bucket(usersBucket), u); err != nil {
			return err
		}
		if err := tx.Bucket(namesBucket).Put([]byte(u.Username), []byte(u.ID)); err != nil {
			return err
		}
		return ctx.Err()
	})
}

var _ setupStore = (*boltStore)(nil)
