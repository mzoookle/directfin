package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDedicatedInvidiousBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	dedicatedInvidiousContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestDedicatedInvidiousPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	dedicatedInvidiousContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func dedicatedInvidiousContract(t *testing.T, open func() (Store, error)) {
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
	music, err := NewSubsonicCredentials(svc, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	check := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v want %v", err, want)
		}
	}
	account := func(role Role) (User, string) {
		t.Helper()
		u, e := NewUser("invtest", "Invidious", role)
		check(e, nil)
		u.Username += "-" + u.ID
		check(db.Create(ctx, u), nil)
		_, token, e := svc.issueSession(ctx, "web", u)
		check(e, nil)
		return u, token
	}
	admin, at := account(RoleAdmin)
	member, mt := account(RoleMember)
	_, err = c.Rotate(ctx, mt)
	check(err, ErrInvidiousDenied)
	_, err = c.Rotate(ctx, "")
	check(err, ErrUnauthorized)
	check(svc.AdminMemberAction(ctx, mt, member.ID, member.Revision, "remote-video-enable", ""), ErrUnauthorized)
	check(svc.AdminMemberAction(ctx, at, admin.ID, admin.Revision, "remote-video-disable", ""), ErrUnauthorized)
	check(svc.AdminMemberAction(ctx, at, member.ID, member.Revision, "remote-video-enable", ""), nil)
	member, err = db.ByID(ctx, member.ID)
	check(err, nil)
	_, mt, err = svc.issueSession(ctx, "web", member)
	check(err, nil)
	status, err := c.Status(ctx, mt)
	check(err, nil)
	if !status.Allowed || status.Configured {
		t.Fatal("unexpected status")
	}
	key, err := c.Rotate(ctx, mt)
	check(err, nil)
	mk, err := music.RotateAPIKey(ctx, mt)
	check(err, nil)
	_, err = c.Authenticate(ctx, mk)
	check(err, ErrUnauthorized)
	_, err = music.AuthenticateMusic(ctx, url.Values{"apiKey": {key}})
	check(err, ErrSubsonicKey)
	p, err := c.Authenticate(ctx, key)
	check(err, nil)
	if p.ID != member.ID {
		t.Fatal("wrong account")
	}
	digest := sha256.Sum256([]byte(key))
	_, err = c.ValidateGrant(ctx, p.ID, p.Revision, digest)
	check(err, nil)
	_, err = c.ValidateLocalGrant(ctx, p.ID, p.Revision, digest)
	check(err, nil)
	_, err = c.ValidateGrant(ctx, admin.ID, admin.Revision, digest)
	check(err, ErrUnauthorized)
	key2, err := c.Rotate(ctx, mt)
	check(err, nil)
	_, err = c.ValidateGrant(ctx, p.ID, p.Revision, digest)
	check(err, ErrUnauthorized)
	_, err = music.AuthenticateMusic(ctx, url.Values{"apiKey": {mk}})
	check(err, nil)
	check(db.Close(), nil)
	db = nil
	db, err = open()
	check(err, nil)
	svc = NewService(db)
	c, err = NewInvidiousCredentials(svc)
	check(err, nil)
	_, err = c.Authenticate(ctx, key2)
	check(err, nil)
	check(svc.AdminMemberAction(ctx, at, member.ID, member.Revision, "remote-video-disable", ""), nil)
	_, err = c.Authenticate(ctx, key2)
	check(err, ErrUnauthorized)
	member, err = db.ByID(ctx, member.ID)
	check(err, nil)
	_, mt, err = svc.issueSession(ctx, "web", member)
	check(err, nil)
	_, err = c.Rotate(ctx, mt)
	check(err, ErrInvidiousDenied)
	check(svc.AdminMemberAction(ctx, at, member.ID, member.Revision, "remote-video-enable", ""), nil)
	member, err = db.ByID(ctx, member.ID)
	check(err, nil)
	check(svc.AdminMemberAction(ctx, at, member.ID, member.Revision, LibraryPermissionAction(LibraryMovies), ""), nil)
	member, err = db.ByID(ctx, member.ID)
	check(err, nil)
	_, mt, err = svc.issueSession(ctx, "web", member)
	check(err, nil)
	_, err = c.Rotate(ctx, mt)
	check(err, ErrInvidiousDenied)
	// A remote-only member retains Invidious access, but not local audio.
	check(svc.AdminMemberAction(ctx, at, member.ID, member.Revision, LibraryPermissionAction(LibraryRemoteMusic), ""), nil)
	member, err = db.ByID(ctx, member.ID)
	check(err, nil)
	_, mt, err = svc.issueSession(ctx, "web", member)
	check(err, nil)
	remoteKey, err := c.Rotate(ctx, mt)
	check(err, nil)
	remoteDigest := sha256.Sum256([]byte(remoteKey))
	_, err = c.ValidateGrant(ctx, member.ID, member.Revision, remoteDigest)
	check(err, nil)
	_, err = c.ValidateLocalGrant(ctx, member.ID, member.Revision, remoteDigest)
	check(err, ErrInvidiousDenied)
	ak, err := c.Rotate(ctx, at)
	check(err, nil)
	_, err = c.Authenticate(ctx, ak)
	check(err, nil)
	_, err = c.ValidateLocalGrant(ctx, admin.ID, admin.Revision, sha256.Sum256([]byte(ak)))
	check(err, nil)
	check(c.Revoke(ctx, at), nil)
	_, err = c.Authenticate(ctx, ak)
	check(err, ErrUnauthorized)
}
