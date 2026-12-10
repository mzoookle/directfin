package identity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(context.Background(), filepath.Join(dir, "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	adminContract(t, db)
}
func TestAdminPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	db, err := OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	adminContract(t, db)
}
func adminContract(t *testing.T, db Store) {
	t.Helper()
	ctx := context.Background()
	s := NewService(db)
	makeUser := func(prefix string, role Role) User {
		t.Helper()
		u, e := NewUser(prefix, prefix, role)
		if e != nil {
			t.Fatal(e)
		}
		u.Username += "-" + u.ID
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		return u
	}
	a, b, m, n := makeUser("admin-a", RoleAdmin), makeUser("admin-b", RoleAdmin), makeUser("admin-m", RoleMember), makeUser("admin-n", RoleMember)
	issue := func(u User, p string) string {
		t.Helper()
		_, v, e := s.issueSession(ctx, p, u)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	at, bt, mt, jt, nt := issue(a, "web"), issue(b, "web"), issue(m, "web"), issue(m, "jellyfin"), issue(n, "web")
	require := func(e, want error) {
		t.Helper()
		if !errors.Is(e, want) {
			t.Fatalf("got %v want %v", e, want)
		}
	}
	for _, token := range []string{"", mt, jt, issue(a, "emby")} {
		_, e := s.AdminAccounts(ctx, token, "")
		require(e, ErrUnauthorized)
		require(s.AdminMemberAction(ctx, token, m.ID, m.Revision, "disable", ""), ErrUnauthorized)
	}
	require(s.AdminMemberAction(ctx, at, a.ID, a.Revision, "disable", ""), ErrUnauthorized)
	require(s.AdminMemberAction(ctx, at, b.ID, b.Revision, "reset", "a replacement password"), ErrUnauthorized)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "role", ""), ErrInvalid)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "reset", "short"), ErrInvalid)
	// Keyset pagination on the same ordering, including existing PostgreSQL fixtures.
	for i := 0; i < AdminPageSize+1; i++ {
		makeUser(fmt.Sprintf("admin-page-%02d", i), RoleMember)
	}
	seen := map[string]bool{}
	after := ""
	count := 0
	for {
		page, e := s.AdminAccounts(ctx, at, after)
		if e != nil {
			t.Fatal(e)
		}
		if len(page.Accounts) > AdminPageSize {
			t.Fatal("unbounded page")
		}
		for _, x := range page.Accounts {
			if x.Username <= after || seen[x.ID] {
				t.Fatal("duplicate or unordered listing")
			}
			after = x.Username
			seen[x.ID] = true
			count++
		}
		if page.Next == "" {
			break
		}
		if page.Next != after {
			t.Fatal("bad cursor")
		}
	}
	if count < AdminPageSize+5 || !seen[a.ID] || !seen[m.ID] {
		t.Fatal("missing accounts")
	}
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "revoke", ""), nil)
	_, e := s.Resolve(ctx, "web", mt)
	require(e, ErrUnauthorized)
	_, e = s.Resolve(ctx, "jellyfin", jt)
	require(e, ErrUnauthorized)
	_, e = s.Resolve(ctx, "web", nt)
	require(e, nil)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "disable", ""), ErrConflict)
	m, e = db.ByID(ctx, m.ID)
	require(e, nil)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "disable", ""), nil)
	m, e = db.ByID(ctx, m.ID)
	require(e, nil)
	if !m.Disabled {
		t.Fatal("not disabled")
	}
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "enable", ""), nil)
	m, e = db.ByID(ctx, m.ID)
	require(e, nil)
	if m.Disabled {
		t.Fatal("not enabled")
	}
	mt = issue(m, "web")
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "reset", "replacement media password"), nil)
	_, e = s.Resolve(ctx, "web", mt)
	require(e, ErrUnauthorized)
	_, _, e = s.Login(ctx, "jellyfin", m.Username, "replacement media password")
	require(e, nil)
	m, e = db.ByID(ctx, m.ID)
	require(e, nil)
	if m.PasswordHash == "" {
		t.Fatal("password missing")
	}
	// Directly exercise the transaction's second authorization check after logout.
	_, digest, _ := parseToken(at)
	op := adminMutation{actorID: a.ID, digest: digest, actorRevision: a.Revision, targetID: m.ID, targetRevision: m.Revision, action: "disable", now: s.now().Unix()}
	require(s.Logout(ctx, "web", at), nil)
	require(db.(adminStore).mutateMember(ctx, op), ErrUnauthorized)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "disable", ""), ErrUnauthorized)
	// An administrator demoted after initial authorization cannot mutate members.
	_, digest, _ = parseToken(bt)
	op.actorID, op.digest, op.actorRevision = b.ID, digest, b.Revision
	b.Role = RoleMember
	_, e = db.Update(ctx, b)
	require(e, nil)
	require(db.(adminStore).mutateMember(ctx, op), ErrUnauthorized)
	_, e = s.AdminAccounts(ctx, bt, "")
	require(e, ErrUnauthorized)
	current, e := db.ByID(ctx, m.ID)
	require(e, nil)
	if current.Disabled || current.Revision != m.Revision {
		t.Fatal("rejected mutation changed account")
	}
}
