package identity

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	bolt "go.etcd.io/bbolt"
)

// Reconstruct the v4 schema using an actual database with account, identity and
// session records, then reopen it through the normal startup migration.
func TestBoltV4SubsonicMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "identity.db")
	db, err := OpenBolt(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	u, err := NewUser("migration", "Migration", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	key := OIDCKey{Issuer: "https://idp.example.test/realms/directfin", Subject: "migration"}
	if err = db.(OIDCStore).CreateOIDCUser(ctx, key, u); err != nil {
		t.Fatal(err)
	}
	_, token, err := NewService(db).issueSession(ctx, "web", u)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if err := tx.DeleteBucket(subsonicKeysBucket); err != nil {
			return err
		}
		if err := tx.DeleteBucket(subsonicBucket); err != nil {
			return err
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("4"))
	}); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = OpenBolt(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if got, e := db.(OIDCStore).ByOIDC(ctx, key); e != nil || got.ID != u.ID {
		t.Fatal("migration lost link", e)
	}
	if p, e := NewService(db).Resolve(ctx, "web", token); e != nil || p.ID != u.ID {
		t.Fatal("migration lost session", e)
	}
	if err = db.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if string(tx.Bucket(metadataBucket).Get([]byte("version"))) != "13" || tx.Bucket(subsonicBucket) == nil {
			return ErrInvalid
		}
		return nil
	}); err != nil {
		t.Fatal("migration incomplete", err)
	}
}
