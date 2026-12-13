package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWebHistoryBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	webHistoryContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestWebHistoryPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	webHistoryContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func webHistoryContract(t *testing.T, open func() (Store, error)) {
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
	account := func(role Role) (User, string) {
		t.Helper()
		u, e := NewUser("webhistory", "Web History", role)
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
	u, token := account(RoleAdmin)
	_, other := account(RoleAdmin)
	_, denied := account(RoleMember)
	check := func(token, op, id string, want []string, wantErr error) {
		t.Helper()
		got, e := c.WebHistory(ctx, token, op, id)
		if !errors.Is(e, wantErr) {
			t.Fatalf("%s error %v want %v", op, e, wantErr)
		}
		if op == "list" && e == nil && !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	check(token, "add", "abcdefghijk", nil, nil) // no API key configured
	check(token, "list", "", []string{"abcdefghijk"}, nil)
	check(other, "list", "", []string{}, nil)
	check(denied, "list", "", nil, ErrInvidiousDenied)
	check(token, "add", "df12345678B", nil, ErrInvalid)
	check(token, "clear", "", nil, ErrInvalid)
	key, e := c.Rotate(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	digest := sha256.Sum256([]byte(key))
	api := func(op, id string, want []string) {
		t.Helper()
		got, e := c.History(ctx, u.ID, u.Revision, digest, op, id, true)
		if e != nil || (op == "list" && !reflect.DeepEqual(got, want)) {
			t.Fatalf("API %s: %v %v", op, got, e)
		}
	}
	api("list", "", []string{"abcdefghijk"})
	api("add", "abcdefghij2", nil)
	api("add", "df12345678B", nil)
	check(token, "list", "", []string{"abcdefghij2", "abcdefghijk"}, nil)
	check(token, "delete", "abcdefghijk", nil, nil)
	api("list", "", []string{"df12345678B", "abcdefghij2"})
	if e = c.Revoke(ctx, token); e != nil {
		t.Fatal(e)
	}
	check(token, "list", "", []string{"abcdefghij2"}, nil)
	a, e := c.access(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.Logout(ctx, "web", token); e != nil {
		t.Fatal(e)
	}
	check(token, "list", "", nil, ErrUnauthorized)
	_, e = db.(invidiousHistoryStore).invidiousHistory(ctx, invidiousHistoryRequest{id: u.ID, op: "add", videoID: "abcdefghijk", web: &a})
	if !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("revoked session accepted: %v", e)
	}
}
