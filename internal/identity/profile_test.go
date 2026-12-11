package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(context.Background(), filepath.Join(dir, "profile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	profileContract(t, db)
}
func TestProfilePostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	db, err := OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	profileContract(t, db)
}
func profileContract(t *testing.T, db Store) {
	t.Helper()
	ctx := context.Background()
	svc := NewService(db)
	makeUser := func(prefix string) User {
		t.Helper()
		u, e := NewUser(prefix, prefix, RoleMember)
		if e != nil {
			t.Fatal(e)
		}
		u.Username += "-" + u.ID
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		return u
	}
	a, b := makeUser("profile-a"), makeUser("profile-b")
	issue := func(u User, protocol string) string {
		t.Helper()
		_, v, e := svc.issueSession(ctx, protocol, u)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	token, other := issue(a, "web"), issue(b, "web")
	oldMedia := issue(a, "jellyfin")
	p, e := svc.Profile(ctx, token)
	if e != nil || p.ID != a.ID || p.PasswordSet {
		t.Fatalf("initial profile: %v", e)
	}
	if _, e = svc.Profile(ctx, oldMedia); !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("media token profile: %v", e)
	}
	if e = svc.ChangeMediaPassword(ctx, oldMedia, "", "first local password"); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("media token changed password", e)
	}
	if e = svc.ChangeMediaPassword(ctx, token, "", "short"); !errors.Is(e, ErrInvalid) {
		t.Fatal("short password accepted", e)
	}
	if e = svc.ChangeMediaPassword(ctx, token, "", "first local password"); e != nil {
		t.Fatal(e)
	}
	if _, e = svc.Resolve(ctx, "web", token); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("old browser token accepted", e)
	}
	if _, e = svc.Resolve(ctx, "jellyfin", oldMedia); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("old media token accepted", e)
	}
	if p, e = svc.Profile(ctx, other); e != nil || p.ID != b.ID || p.PasswordSet {
		t.Fatal("other account changed", e)
	}
	login := func(protocol, password string) string {
		t.Helper()
		_, v, e := svc.Login(ctx, protocol, a.Username, password)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	token = login("web", "first local password")
	media := login("emby", "first local password")
	if p, e = svc.Profile(ctx, token); e != nil || !p.PasswordSet {
		t.Fatal("password status not set", e)
	}
	if e = svc.ChangeMediaPassword(ctx, token, "wrong local password", "second local password"); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("wrong current password accepted", e)
	}
	if e = svc.ChangeMediaPassword(ctx, token, "first local password", "second local password"); e != nil {
		t.Fatal(e)
	}
	if _, e = svc.Resolve(ctx, "emby", media); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("old Emby session accepted", e)
	}
	if _, _, e = svc.Login(ctx, "web", a.Username, "first local password"); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("old password accepted", e)
	}
	token = login("web", "second local password")
	_ = login("jellyfin", "second local password")
	a, e = db.ByID(ctx, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	a.Disabled = true
	if _, e = db.Update(ctx, a); e != nil {
		t.Fatal(e)
	}
	if e = svc.ChangeMediaPassword(ctx, token, "second local password", "third local password"); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("disabled user changed password", e)
	}
	if _, e = svc.Profile(ctx, token); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("disabled user profile accepted", e)
	}
}
