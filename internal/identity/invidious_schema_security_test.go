package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
	"os"
	"path/filepath"
	"testing"
)

// A database already marked v14 must fail closed rather than silently
// recreating a missing account bucket and losing data/permission state.
func TestInvidiousSchemaMissingBucket(t *testing.T) {
	for _, bucket := range [][]byte{libraryPermissionsBucket, invidiousBucket, invidiousHistoryBucket, invidiousSubscriptionsBucket, invidiousPlaylistsBucket, invidiousProgressBucket, invidiousWatchLaterBucket} {
		t.Run(string(bucket), func(t *testing.T) {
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
			err = db.(*boltStore).db.Update(func(tx *bolt.Tx) error { return tx.DeleteBucket(bucket) })
			closeErr := db.Close()
			if err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
			reopened, err := OpenBolt(ctx, path)
			if err == nil {
				reopened.Close()
				t.Fatal("damaged current-version database opened")
			}
		})
	}
}
