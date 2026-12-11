package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryPermissionsBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	libraryPermissionsContract(t, db)
}
func TestLibraryPermissionsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	db, err := OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	libraryPermissionsContract(t, db)
}
func TestLibraryPermissionActions(t *testing.T) {
	for i := 0; i <= 15; i++ {
		mask := LibraryPermissions(i)
		got, ok := parseLibraryPermissionAction(LibraryPermissionAction(mask))
		if !ok || got != mask || mask.Movies() != (i&1 != 0) || mask.TV() != (i&2 != 0) || mask.LocalMusic() != (i&4 != 0) || mask.RemoteMusic() != (i&8 != 0) {
			t.Fatalf("bad permission mask %d", i)
		}
	}
	for _, bad := range []string{"permissions:", "permissions:16", "permissions:256", "permissions:-1", "permissions:01", "permissions: 1", "permissions:+1", "permission:1", "permissions:1:2"} {
		if _, ok := parseLibraryPermissionAction(bad); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
}
func libraryPermissionsContract(t *testing.T, db Store) {
	t.Helper()
	ctx := context.Background()
	s := NewService(db)
	create := func(name string, role Role) User {
		t.Helper()
		u, err := NewUser(name, name, role)
		if err != nil {
			t.Fatal(err)
		}
		u.Username += "-" + u.ID
		if err = db.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	issue := func(u User, protocol string) (Principal, string) {
		t.Helper()
		p, token, err := s.issueSession(ctx, protocol, u)
		if err != nil {
			t.Fatal(err)
		}
		return p, token
	}
	require := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	access := func(p Principal, want LibraryPermissions) {
		t.Helper()
		got, err := s.LibraryAccess(ctx, p)
		if err != nil || got != want {
			t.Fatalf("library access %d, want %d: %v", got, want, err)
		}
	}
	a, m, n := create("acl-admin", RoleAdmin), create("acl-member", RoleMember), create("acl-other", RoleMember)
	ap, at := issue(a, "web")
	mp, mt := issue(m, "web")
	np, nt := issue(n, "web")
	_, jt := issue(a, "jellyfin")
	access(ap, LibraryAll)
	access(mp, LibraryAll)
	access(np, LibraryAll)
	_, err := s.LibraryAccess(ctx, Principal{})
	require(err, ErrUnauthorized)
	for _, tok := range []string{"", mt, jt} {
		require(s.AdminMemberAction(ctx, tok, m.ID, m.Revision, LibraryPermissionAction(0), ""), ErrUnauthorized)
	}
	require(s.AdminMemberAction(ctx, at, a.ID, a.Revision, LibraryPermissionAction(0), ""), ErrUnauthorized)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "permissions:16", ""), ErrInvalid)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, LibraryPermissionAction(0), "unexpected"), ErrInvalid)
	mask := LibraryMovies | LibraryLocalMusic
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, LibraryPermissionAction(mask), ""), nil)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, LibraryPermissionAction(LibraryAll), ""), ErrConflict)
	_, err = s.Resolve(ctx, "web", mt)
	require(err, ErrUnauthorized)
	_, err = s.LibraryAccess(ctx, mp)
	require(err, ErrUnauthorized)
	access(np, LibraryAll)
	_, err = s.Resolve(ctx, "web", nt)
	require(err, nil)
	m, err = db.ByID(ctx, m.ID)
	require(err, nil)
	mp, mt = issue(m, "web")
	access(mp, mask)
	// The directory exposes only permission flags and must report explicit zero.
	checkDirectory := func(want LibraryPermissions) {
		t.Helper()
		after := ""
		for {
			page, err := s.AdminAccounts(ctx, at, after)
			require(err, nil)
			for _, acc := range page.Accounts {
				if acc.ID == m.ID {
					if acc.Permissions != want {
						t.Fatalf("directory mask %d want %d", acc.Permissions, want)
					}
					return
				}
			}
			if page.Next == "" {
				t.Fatal("member absent from directory")
			}
			after = page.Next
		}
	}
	checkDirectory(mask)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, LibraryPermissionAction(0), ""), nil)
	m, err = db.ByID(ctx, m.ID)
	require(err, nil)
	mp, mt = issue(m, "web")
	access(mp, 0)
	checkDirectory(0)
	// A role change does not erase the member's policy; current role is read from storage.
	m.Role = RoleAdmin
	m, err = db.Update(ctx, m)
	require(err, nil)
	mp, _ = issue(m, "web")
	access(mp, LibraryAll)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, LibraryPermissionAction(LibraryAll), ""), ErrUnauthorized)
	m.Role = RoleMember
	m, err = db.Update(ctx, m)
	require(err, nil)
	mp, mt = issue(m, "web")
	access(mp, 0)
	// The same transaction must reject a stale or revoked admin session even
	// if it was initially authorized by the service before another request.
	_, digest, _ := parseToken(at)
	stale := adminMutation{actorID: a.ID, digest: digest, targetID: m.ID, actorRevision: a.Revision, targetRevision: m.Revision, action: LibraryPermissionAction(LibraryAll), now: s.now().Unix()}
	require(s.Logout(ctx, "web", at), nil)
	require(db.(adminStore).mutateMember(ctx, stale), ErrUnauthorized)
	access(mp, 0)
	_, at = issue(a, "web")
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, LibraryPermissionAction(LibraryAll), ""), nil)
	m, err = db.ByID(ctx, m.ID)
	require(err, nil)
	mp, _ = issue(m, "web")
	access(mp, LibraryAll)
	require(s.AdminMemberAction(ctx, at, m.ID, m.Revision, "disable", ""), nil)
	_, err = s.LibraryAccess(ctx, mp)
	require(err, ErrUnauthorized)
}
