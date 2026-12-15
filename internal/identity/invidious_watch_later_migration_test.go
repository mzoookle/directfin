package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
	"os"
	"path/filepath"
	"testing"
)

func TestWatchLaterBoltV12Migration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.db")
	db, err := OpenBolt(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	u, err := NewUser("watchlatermigration", "Watch Later migration", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	// Simulate the previous schema with the existing progress bucket intact.
	err = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if err := tx.DeleteBucket(invidiousWatchLaterBucket); err != nil {
			return err
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("12"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = OpenBolt(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := db.ByID(ctx, u.ID); err != nil || got != u {
		t.Fatal("account lost", err)
	}
	err = db.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if string(tx.Bucket(metadataBucket).Get([]byte("version"))) != "13" || tx.Bucket(invidiousWatchLaterBucket) == nil || tx.Bucket(invidiousProgressBucket) == nil || tx.Bucket(invidiousPlaylistsBucket) == nil {
			return ErrInvalid
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
