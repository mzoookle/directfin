package identity

import (
	"context"
	"crypto/sha256"
	"directfin/internal/invidiousaccount"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWebSubscriptionsBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	webSubscriptionsContract(t, func() (Store, error) { return OpenBolt(context.Background(), filepath.Join(dir, "identity.db")) })
}
func TestWebSubscriptionsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	webSubscriptionsContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func webSubscriptionsContract(t *testing.T, open func() (Store, error)) {
	ctx := context.Background()
	db, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(db)
	c, err := NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	account := func() (User, string) {
		t.Helper()
		u, e := NewUser("websubs", "Web subscriptions", RoleAdmin)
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
		return u, token
	}
	a, token := account()
	_, other := account()
	remote := invidiousaccount.Subscription{Author: "Remote", AuthorID: "UCabcdefghijklmnopqrstuv"}
	local := invidiousaccount.Subscription{Author: "Local", AuthorID: "UCdf1234567890123456789B"}
	empty := invidiousaccount.Subscription{}
	web := func(token, op string, row invidiousaccount.Subscription, want []invidiousaccount.Subscription, wantErr error) {
		t.Helper()
		got, e := c.WebSubscriptions(ctx, token, op, row)
		if !errors.Is(e, wantErr) {
			t.Fatalf("%s: %v want %v", op, e, wantErr)
		}
		if op == "list" && e == nil && !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	web(token, "add", remote, nil, nil)
	web(token, "add", remote, nil, nil)
	web(token, "list", empty, []invidiousaccount.Subscription{remote}, nil)
	web(other, "list", empty, []invidiousaccount.Subscription{}, nil)
	web(token, "add", local, nil, ErrInvalid)
	key, e := c.Rotate(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	digest := sha256.Sum256([]byte(key))
	rows, e := c.Subscriptions(ctx, a.ID, a.Revision, digest, "list", empty, true)
	if e != nil || !reflect.DeepEqual(rows, []invidiousaccount.Subscription{remote}) {
		t.Fatal(rows, e)
	}
	if _, e = c.Subscriptions(ctx, a.ID, a.Revision, digest, "add", local, true); e != nil {
		t.Fatal(e)
	}
	web(token, "list", empty, []invidiousaccount.Subscription{remote}, nil)
	web(token, "delete", invidiousaccount.Subscription{AuthorID: local.AuthorID}, nil, ErrInvalid)
	web(token, "delete", invidiousaccount.Subscription{AuthorID: remote.AuthorID}, nil, nil)
	rows, e = c.Subscriptions(ctx, a.ID, a.Revision, digest, "list", empty, true)
	if e != nil || !reflect.DeepEqual(rows, []invidiousaccount.Subscription{local}) {
		t.Fatal(rows, e)
	}
	if _, e = c.Subscriptions(ctx, a.ID, a.Revision, digest, "add", remote, true); e != nil {
		t.Fatal(e)
	}
	web(token, "list", empty, []invidiousaccount.Subscription{remote}, nil)
	if e = svc.Logout(ctx, "web", token); e != nil {
		t.Fatal(e)
	}
	web(token, "list", empty, nil, ErrUnauthorized)
}
