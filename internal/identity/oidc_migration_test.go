package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
	"os"
	"path/filepath"
	"testing"
)

func TestBoltV3OIDCMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(dir, "identity.db")
	db, e := OpenBolt(ctx, file)
	if e != nil {
		t.Fatal(e)
	}
	u, e := NewUser("old", "Existing user", RoleMember)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Create(ctx, u); e != nil {
		t.Fatal(e)
	}
	svc := NewService(db)
	_, media, e := svc.issueSession(ctx, "jellyfin", u)
	if e != nil {
		t.Fatal(e)
	}
	_, web, e := svc.issueSession(ctx, "web", u)
	if e != nil {
		t.Fatal(e)
	}
	// Recreate the v3 shape (identical account/session buckets, no OIDC buckets).
	e = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if e := tx.DeleteBucket(oidcLinksBucket); e != nil {
			return e
		}
		if e := tx.DeleteBucket(oidcUsersBucket); e != nil {
			return e
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("3"))
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db, e = OpenBolt(ctx, file)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	svc = NewService(db)
	for _, s := range []struct{ protocol, token string }{{"jellyfin", media}, {"web", web}} {
		p, e := svc.Resolve(ctx, s.protocol, s.token)
		if e != nil || p.ID != u.ID {
			t.Fatal("v3 session not preserved", e)
		}
	}
	e = db.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if string(tx.Bucket(metadataBucket).Get([]byte("version"))) != "13" || tx.Bucket(oidcLinksBucket) == nil || tx.Bucket(oidcUsersBucket) == nil {
			t.Fatal("migration incomplete")
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
