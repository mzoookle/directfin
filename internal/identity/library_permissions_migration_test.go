package identity

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestBoltV6LibraryPermissionsMigration(t *testing.T) {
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
			_ = db.Close()
		}
	}()
	create := func(name string, role Role) User {
		t.Helper()
		u, e := NewUser(name, name, role)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		return u
	}
	member, admin := create("member", RoleMember), create("admin", RoleAdmin)
	svc := NewService(db)
	_, token, e := svc.issueSession(ctx, "web", member)
	if e != nil {
		t.Fatal(e)
	}
	key := strings.Repeat("ab", 32)
	creds, e := NewSubsonicCredentials(svc, key)
	if e != nil {
		t.Fatal(e)
	}
	pass, e := creds.Rotate(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	apiKey, e := creds.RotateAPIKey(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	// Reconstruct a v6 database while retaining all preexisting credential data.
	if e = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if e := tx.DeleteBucket(libraryPermissionsBucket); e != nil {
			return e
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("6"))
	}); e != nil {
		t.Fatal(e)
	}
	reopen := func() {
		t.Helper()
		if e := db.Close(); e != nil {
			t.Fatal(e)
		}
		db = nil
		var e error
		db, e = OpenBolt(ctx, path)
		if e != nil {
			t.Fatal(e)
		}
		svc = NewService(db)
	}
	reopen()
	p, e := svc.Resolve(ctx, "web", token)
	if e != nil {
		t.Fatal(e)
	}
	if mask, e := svc.LibraryAccess(ctx, p); e != nil || mask != LibraryAll {
		t.Fatal("migration lost default access", e)
	}
	_, at, e := svc.issueSession(ctx, "web", admin)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.AdminMemberAction(ctx, at, member.ID, member.Revision, LibraryPermissionAction(0), ""); e != nil {
		t.Fatal(e)
	}
	reopen()
	creds, e = NewSubsonicCredentials(svc, key)
	if e != nil {
		t.Fatal(e)
	}
	for _, q := range []url.Values{{"u": {member.Username}, "p": {pass}}, {"apiKey": {apiKey}}} {
		p, e = creds.AuthenticateMusic(ctx, q)
		if e != nil || p.ID != member.ID {
			t.Fatal("lost music credential", e)
		}
		if mask, e := svc.LibraryAccess(ctx, p); e != nil || mask != 0 {
			t.Fatal("lost stored deny policy", e)
		}
	}
	if e = db.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if string(tx.Bucket(metadataBucket).Get([]byte("version"))) != "13" {
			return ErrInvalid
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	// Corrupt policy values must never become implicit full access.
	if e = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(libraryPermissionsBucket).Put([]byte(member.ID), []byte{255})
	}); e != nil {
		t.Fatal(e)
	}
	if mask, e := svc.LibraryAccess(ctx, p); e == nil || mask != 0 {
		t.Fatal("corrupt permission failed open")
	}
	if e = db.(*boltStore).db.Update(func(tx *bolt.Tx) error { return tx.DeleteBucket(libraryPermissionsBucket) }); e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	if bad, e := OpenBolt(ctx, path); e == nil {
		_ = bad.Close()
		t.Fatal("missing v7 policy bucket was recreated")
	}
}
