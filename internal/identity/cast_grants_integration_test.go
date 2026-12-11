package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCastGrantBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	castGrantContract(t, db)
}
func TestCastGrantPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	db, err := OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	castGrantContract(t, db)
}
func castGrantContract(t *testing.T, db Store) {
	t.Helper()
	ctx := context.Background()
	svc := NewService(db)
	create := func(role Role) User {
		t.Helper()
		u, err := NewUser("cast", "Cast test", role)
		if err != nil {
			t.Fatal(err)
		}
		u.Username += "-" + u.ID
		if err = db.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	issue := func(u User, protocol string) string {
		t.Helper()
		_, token, err := svc.issueSession(ctx, protocol, u)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	admin, member, other := create(RoleAdmin), create(RoleMember), create(RoleMember)
	at, mt, ot := issue(admin, "web"), issue(member, "web"), issue(other, "web")
	g, err := NewCastGrants(svc, strings.Repeat("x", 32))
	if err != nil {
		t.Fatal(err)
	}
	movie := CastResource{Kind: CastMovie, Item: strings.Repeat("a", 32), Source: strings.Repeat("b", 32)}
	audio := CastResource{Kind: CastRemoteAudio, Item: "yt:abcdefghijk"}
	makeGrant := func(tok string, r CastResource) string {
		t.Helper()
		grant, e := g.Issue(ctx, tok, r)
		if e != nil {
			t.Fatal(e)
		}
		return grant
	}
	check := func(grant string, r CastResource, owner string, want error) {
		t.Helper()
		p, e := g.Resolve(ctx, grant, r)
		if !errors.Is(e, want) || (want == nil && p.ID != owner) {
			t.Fatalf("resolution: %v; want %v", e, want)
		}
	}
	mg, og, ag := makeGrant(mt, movie), makeGrant(ot, movie), makeGrant(mt, audio)
	check(mg, movie, member.ID, nil)
	check(ag, audio, member.ID, nil)
	check(og, movie, other.ID, nil)
	if err = svc.AdminMemberAction(ctx, at, member.ID, member.Revision, LibraryPermissionAction(LibraryMovies), ""); err != nil {
		t.Fatal(err)
	}
	check(mg, movie, "", ErrUnauthorized)
	check(ag, audio, "", ErrUnauthorized)
	check(og, movie, other.ID, nil)
	member, err = db.ByID(ctx, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	mt = issue(member, "web")
	mg = makeGrant(mt, movie)
	if _, err = g.Issue(ctx, mt, audio); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("remote grant issued to movie-only member")
	}
	check(mg, movie, member.ID, nil)
	if err = svc.Logout(ctx, "web", mt); err != nil {
		t.Fatal(err)
	}
	check(mg, movie, "", ErrUnauthorized)
	check(og, movie, other.ID, nil)
	mt = issue(member, "web")
	mg = makeGrant(mt, movie)
	if err = svc.AdminMemberAction(ctx, at, member.ID, member.Revision, "disable", ""); err != nil {
		t.Fatal(err)
	}
	check(mg, movie, "", ErrUnauthorized)
	check(og, movie, other.ID, nil)
}
