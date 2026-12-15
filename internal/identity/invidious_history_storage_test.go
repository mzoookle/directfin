package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestInvidiousHistoryBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	historyStoreContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestInvidiousHistoryPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	historyStoreContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func historyStoreContract(t *testing.T, open func() (Store, error)) {
	ctx := context.Background()
	db, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	svc := NewService(db)
	c, err := NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	account := func() (User, string, string) {
		t.Helper()
		u, e := NewUser("history", "History", RoleAdmin)
		if e != nil {
			t.Fatal(e)
		}
		u.Username += "-" + u.ID
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		_, token, e := svc.issueSession(ctx, "web", u)
		if e != nil {
			t.Fatal(e)
		}
		key, e := c.Rotate(ctx, token)
		if e != nil {
			t.Fatal(e)
		}
		return u, token, key
	}
	a, token, key := account()
	b, _, other := account()
	run := func(u User, key, op, id string, local bool, want []string, wantErr error) {
		t.Helper()
		got, e := c.History(ctx, u.ID, u.Revision, sha256.Sum256([]byte(key)), op, id, local)
		if !errors.Is(e, wantErr) {
			t.Fatalf("%s error %v, want %v", op, e, wantErr)
		}
		if op == "list" && e == nil && !reflect.DeepEqual(got, want) {
			t.Fatalf("history %v, want %v", got, want)
		}
	}
	run(a, key, "add", "abcdefghijk", true, nil, nil)
	run(a, key, "add", "df12345678B", true, nil, nil)
	run(a, key, "add", "abcdefghijk", true, nil, nil)
	run(a, key, "list", "", true, []string{"abcdefghijk", "df12345678B"}, nil)
	run(a, key, "list", "", false, []string{"abcdefghijk"}, nil)
	run(b, other, "list", "", true, []string{}, nil)
	run(a, other, "clear", "", true, nil, ErrUnauthorized)
	progressStorageCheck(t, ctx, c, a, b, key, other)
	webProgressStorageCheck(t, ctx, c, a, token, key)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = open()
	if err != nil {
		t.Fatal(err)
	}
	svc = NewService(db)
	c, err = NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	run(a, key, "list", "", true, []string{"abcdefghijk", "df12345678B"}, nil)
	assertStoredProgress(t, ctx, c, a, key, 7000)
	newKey, err := c.Rotate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	assertStoredProgress(t, ctx, c, a, newKey, 7000)
	run(a, key, "clear", "", true, nil, ErrUnauthorized)
	run(a, newKey, "delete", "df12345678B", true, nil, nil)
	run(a, newKey, "list", "", true, []string{"abcdefghijk"}, nil)
	run(a, newKey, "clear", "", true, nil, nil)
	run(a, newKey, "list", "", true, []string{}, nil)
	assertStoredProgress(t, ctx, c, a, newKey, 0)
}

// Simulate a v8 database with an existing account and dedicated credential.
func TestInvidiousHistoryBoltV8Migration(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	u, err := NewUser("historymigration", "History", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	svc := NewService(db)
	c, err := NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	_, session, err := svc.issueSession(ctx, "web", u)
	if err != nil {
		t.Fatal(err)
	}
	key, err := c.Rotate(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if e := tx.DeleteBucket(invidiousHistoryBucket); e != nil {
			return e
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("8"))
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
	c, err = NewInvidiousCredentials(NewService(db))
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Authenticate(ctx, key)
	if err != nil || p.ID != u.ID {
		t.Fatal("credential lost", err)
	}
	if _, err = c.History(ctx, p.ID, p.Revision, sha256.Sum256([]byte(key)), "add", "abcdefghijk", true); err != nil {
		t.Fatal(err)
	}
	got, err := c.History(ctx, p.ID, p.Revision, sha256.Sum256([]byte(key)), "list", "", true)
	if err != nil || !reflect.DeepEqual(got, []string{"abcdefghijk"}) {
		t.Fatal(got, err)
	}
}
