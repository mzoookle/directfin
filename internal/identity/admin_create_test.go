package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminCreateBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	adminCreateContract(t, db)
}
func TestAdminCreatePostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	adminCreateContract(t, db)
}
func adminCreateContract(t *testing.T, db Store) {
	ctx := context.Background()
	s := NewService(db)
	account := func(role Role) (User, string) {
		t.Helper()
		u, e := NewUser("creator", "Creator", role)
		if e != nil {
			t.Fatal(e)
		}
		u.Username += "-" + u.ID
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		_, token, e := s.issueSession(ctx, "web", u)
		if e != nil {
			t.Fatal(e)
		}
		return u, token
	}
	admin, token := account(RoleAdmin)
	_, memberToken := account(RoleMember)
	name := "new-" + admin.ID
	password := "a long test password"
	check := func(e, want error) {
		t.Helper()
		if !errors.Is(e, want) {
			t.Fatalf("got %v want %v", e, want)
		}
	}
	check(s.AdminCreateMember(ctx, memberToken, name, "New member", password, LibraryLocalMusic), ErrUnauthorized)
	check(s.AdminCreateMember(ctx, token, name, "New member", "short", LibraryLocalMusic), ErrInvalid)
	check(s.AdminCreateMember(ctx, token, name, "New member", password, LibraryLocalMusic), nil)
	u, e := db.ByUsername(ctx, name)
	if e != nil {
		t.Fatal(e)
	}
	if u.Role != RoleMember || u.PasswordHash == "" || u.DisplayName != "New member" {
		t.Fatal("wrong account fields")
	}
	mask, e := s.LibraryAccess(ctx, principal(u))
	if e != nil || mask != LibraryLocalMusic {
		t.Fatal("wrong initial permissions", e)
	}
	check(s.AdminCreateMember(ctx, token, name, "Duplicate", password, LibraryAll), ErrConflict)
	// A stale actor cannot use the underlying store after logout.
	_, digest, _ := parseToken(token)
	m := adminMutation{actorID: admin.ID, actorRevision: admin.Revision, digest: digest, now: s.now().Unix()}
	check(s.Logout(ctx, "web", token), nil)
	check(s.AdminCreateMember(ctx, token, name+"-2", "New member", password, 0), ErrUnauthorized)
	candidate, e := NewUser(name+"-2", "New member", RoleMember)
	if e != nil {
		t.Fatal(e)
	}
	candidate.PasswordHash = u.PasswordHash
	check(db.(adminCreateStore).createMember(ctx, m, candidate, 0), ErrUnauthorized)
}
