package identity

import (
	"context"
	"crypto/sha256"
	"directfin/internal/invidiousaccount"
	"errors"
	bolt "go.etcd.io/bbolt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInvidiousSubscriptionsBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	subscriptionsStoreContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestInvidiousSubscriptionsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	subscriptionsStoreContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func subscriptionsStoreContract(t *testing.T, open func() (Store, error)) {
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
		u, e := NewUser("subscription", "Subscription", RoleAdmin)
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
	remote := invidiousaccount.Subscription{Author: "Remote", AuthorID: "UCabcdefghijklmnopqrstuv"}
	local := invidiousaccount.Subscription{Author: "Local", AuthorID: "UCdf1234567890123456789B"}
	empty := invidiousaccount.Subscription{}
	run := func(u User, k, op string, row invidiousaccount.Subscription, enabled bool, want []invidiousaccount.Subscription, wantErr error) {
		t.Helper()
		got, e := c.Subscriptions(ctx, u.ID, u.Revision, sha256.Sum256([]byte(k)), op, row, enabled)
		if !errors.Is(e, wantErr) {
			t.Fatalf("%s: %v want %v", op, e, wantErr)
		}
		if op == "list" && e == nil && !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	run(a, key, "add", remote, true, nil, nil)
	run(a, key, "add", remote, true, nil, nil)
	run(a, key, "add", local, false, nil, ErrInvidiousDenied)
	run(a, key, "add", local, true, nil, nil)
	run(a, key, "list", empty, true, []invidiousaccount.Subscription{remote, local}, nil)
	run(a, key, "list", empty, false, []invidiousaccount.Subscription{remote}, nil)
	run(b, other, "list", empty, true, []invidiousaccount.Subscription{}, nil)
	run(a, other, "delete", invidiousaccount.Subscription{AuthorID: remote.AuthorID}, true, nil, ErrUnauthorized)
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
	run(a, key, "list", empty, true, []invidiousaccount.Subscription{remote, local}, nil)
	rotated, err := c.Rotate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	run(a, key, "list", empty, true, nil, ErrUnauthorized)
	run(a, rotated, "delete", invidiousaccount.Subscription{AuthorID: local.AuthorID}, false, nil, nil)
	run(a, rotated, "list", empty, true, []invidiousaccount.Subscription{remote}, nil)
}
func TestInvidiousSubscriptionsBoltV9Migration(t *testing.T) {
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
	u, err := NewUser("submigration", "Subscription migration", RoleAdmin)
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
	_, token, err := svc.issueSession(ctx, "web", u)
	if err != nil {
		t.Fatal(err)
	}
	key, err := c.Rotate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(key))
	if _, err = c.History(ctx, u.ID, u.Revision, digest, "add", "abcdefghijk", true); err != nil {
		t.Fatal(err)
	}
	if err = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if e := tx.DeleteBucket(invidiousSubscriptionsBucket); e != nil {
			return e
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("9"))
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
	got, err := c.History(ctx, u.ID, u.Revision, digest, "list", "", true)
	if err != nil || !reflect.DeepEqual(got, []string{"abcdefghijk"}) {
		t.Fatal(got, err)
	}
	rows, err := c.Subscriptions(ctx, u.ID, u.Revision, digest, "list", invidiousaccount.Subscription{}, true)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
