package identity

import (
	"context"
	bolt "go.etcd.io/bbolt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBoltV5SubsonicKeysMigration(t *testing.T) {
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
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	u, e := NewUser("migration", "Migration", RoleMember)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Create(ctx, u); e != nil {
		t.Fatal(e)
	}
	s := NewService(db)
	_, token, e := s.issueSession(ctx, "web", u)
	if e != nil {
		t.Fatal(e)
	}
	key := strings.Repeat("ab", 32)
	c, e := NewSubsonicCredentials(s, key)
	if e != nil {
		t.Fatal(e)
	}
	pass, e := c.Rotate(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if e := tx.DeleteBucket(subsonicKeysBucket); e != nil {
			return e
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("5"))
	}); e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	db, e = OpenBolt(ctx, file)
	if e != nil {
		t.Fatal(e)
	}
	c, e = NewSubsonicCredentials(NewService(db), key)
	if e != nil {
		t.Fatal(e)
	}
	if p, e := c.AuthenticateMusic(ctx, url.Values{"u": {u.Username}, "p": {pass}}); e != nil || p.ID != u.ID {
		t.Fatal("migration lost app credential", e)
	}
	if _, e = c.RotateAPIKey(ctx, token); e != nil {
		t.Fatal("migration lost session or key bucket", e)
	}
}
