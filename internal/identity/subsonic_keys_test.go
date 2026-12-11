package identity

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubsonicAuthBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	subsonicAuthContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestSubsonicAuthPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	subsonicAuthContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func subsonicAuthContract(t *testing.T, open func() (Store, error)) {
	t.Helper()
	ctx := context.Background()
	db, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	svc := NewService(db)
	encryptionKey := strings.Repeat("ab", 32)
	c, err := NewSubsonicCredentials(svc, encryptionKey)
	if err != nil {
		t.Fatal(err)
	}
	account := func(prefix string) (User, string) {
		t.Helper()
		u, e := NewUser(prefix, prefix, RoleMember)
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
	a, at := account("alice")
	b, bt := account("bob")
	_, media, e := svc.issueSession(ctx, "jellyfin", a)
	if e != nil {
		t.Fatal(e)
	}
	status := func(tok string, want bool) {
		t.Helper()
		got, e := c.APIKeyConfigured(ctx, tok)
		if e != nil || got != want {
			t.Fatal("bad key status", e)
		}
	}
	status(at, false)
	status(bt, false)
	for _, tok := range []string{"", media, "invalid"} {
		if _, e = c.RotateAPIKey(ctx, tok); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("unauthorized rotate", e)
		}
		if e = c.RevokeAPIKey(ctx, tok); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("unauthorized revoke", e)
		}
		if _, e = c.APIKeyConfigured(ctx, tok); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("unauthorized status", e)
		}
	}
	ap, e := c.Rotate(ctx, at)
	if e != nil {
		t.Fatal(e)
	}
	ak, e := c.RotateAPIKey(ctx, at)
	if e != nil {
		t.Fatal(e)
	}
	bk, e := c.RotateAPIKey(ctx, bt)
	if e != nil {
		t.Fatal(e)
	}
	if ak == bk {
		t.Fatal("duplicate key")
	}
	status(at, true)
	status(bt, true)
	raw, e := c.access(ctx, at)
	if e != nil {
		t.Fatal(e)
	}
	digest, e := c.store.subsonicCredential(ctx, raw, subsonicKeyStatus, nil)
	if e != nil {
		t.Fatal(e)
	}
	want := sha256.Sum256([]byte(ak))
	if !bytes.Equal(digest, want[:]) || bytes.Contains(digest, []byte(ak)) {
		t.Fatal("key not stored as digest")
	}
	keyq := func(k string) url.Values { return url.Values{"apiKey": {k}} }
	passq := func(u, p string) url.Values { return url.Values{"u": {u}, "p": {p}} }
	verify := func(q url.Values, u User) {
		t.Helper()
		p, e := c.AuthenticateMusic(ctx, q)
		if e != nil || p.ID != u.ID || p.Username != u.Username {
			t.Fatal("authentication failed", e)
		}
	}
	reject := func(q url.Values, want error) {
		t.Helper()
		if p, e := c.AuthenticateMusic(ctx, q); !errors.Is(e, want) || p.ID != "" {
			t.Fatal("unexpected authentication result", e)
		}
	}
	verify(keyq(ak), a)
	verify(keyq(bk), b)
	verify(passq(a.Username, ap), a)
	verify(passq(a.Username, "enc:"+hex.EncodeToString([]byte(ap))), a)
	sum := md5.Sum([]byte(ap + "abc123"))
	tokenq := url.Values{"u": {a.Username}, "t": {hex.EncodeToString(sum[:])}, "s": {"abc123"}}
	verify(tokenq, a)
	reject(passq(b.Username, ap), ErrUnauthorized)
	reject(passq(a.Username, ak), ErrUnauthorized)
	reject(passq(a.Username, strings.Repeat("x", 64)), ErrUnauthorized)
	reject(passq(a.Username, "enc:bad"), ErrUnauthorized)
	reject(url.Values{"u": {a.Username}, "t": {"abc"}, "s": {"salt"}}, ErrUnauthorized)
	reject(url.Values{"u": {a.Username}, "t": {hex.EncodeToString(sum[:])}, "s": {"wrong"}}, ErrUnauthorized)
	reject(keyq(at), ErrSubsonicKey)
	reject(keyq(media), ErrSubsonicKey)
	reject(keyq("dfsk."+b.ID+ak[37:]), ErrSubsonicKey)
	for _, q := range []url.Values{{"apiKey": {ak}, "u": {""}}, {"apiKey": {ak, bk}}, {"apiKey": {ak}, "p": {ap}}, {"apiKey": {ak}, "s": {""}}, {"APIKEY": {ak}}, {"u": {a.Username, b.Username}, "p": {ap}}, {"u": {a.Username}, "p": {ap}, "t": {""}}} {
		reject(q, ErrSubsonicConflict)
	}
	// These credentials cannot authenticate as a browser or media session.
	if _, e = svc.Resolve(ctx, "web", ak); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("API key accepted as web token", e)
	}
	if _, e = svc.Resolve(ctx, "jellyfin", ak); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("API key accepted as media token", e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	db, e = open()
	if e != nil {
		t.Fatal(e)
	}
	svc = NewService(db)
	c, e = NewSubsonicCredentials(svc, encryptionKey)
	if e != nil {
		t.Fatal(e)
	}
	verify(keyq(ak), a)
	verify(tokenq, a)
	status(at, true)
	ak2, e := c.RotateAPIKey(ctx, at)
	if e != nil || ak2 == ak {
		t.Fatal("rotate", e)
	}
	reject(keyq(ak), ErrSubsonicKey)
	verify(keyq(ak2), a)
	verify(tokenq, a)
	if e = c.RevokeAPIKey(ctx, at); e != nil {
		t.Fatal(e)
	}
	status(at, false)
	reject(keyq(ak2), ErrSubsonicKey)
	verify(keyq(bk), b)
	verify(tokenq, a)
	if e = c.Revoke(ctx, at); e != nil {
		t.Fatal(e)
	}
	reject(tokenq, ErrUnauthorized)
	if _, e = svc.Resolve(ctx, "jellyfin", media); e != nil {
		t.Fatal("key operations revoked media", e)
	}
	if e = svc.Logout(ctx, "web", at); e != nil {
		t.Fatal(e)
	}
	if _, e = c.RotateAPIKey(ctx, at); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("logged out rotation", e)
	}
	b.Disabled = true
	if _, e = db.Update(ctx, b); e != nil {
		t.Fatal(e)
	}
	reject(keyq(bk), ErrSubsonicKey)
	if e = c.RevokeAPIKey(ctx, bt); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("disabled revocation", e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	if p, e := c.AuthenticateMusic(ctx, keyq(bk)); e == nil || p.ID != "" {
		t.Fatal("database outage accepted key")
	}
}
