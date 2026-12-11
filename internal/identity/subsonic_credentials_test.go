package identity

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubsonicCredentialsBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "identity.db")
	subsonicCredentialContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestSubsonicCredentialsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	subsonicCredentialContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}

func subsonicCredentialContract(t *testing.T, open func() (Store, error)) {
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
	alice, bob := makeUser("alice"), makeUser("bob")
	service := NewService(db)
	key := strings.Repeat("ab", 32)
	for _, bad := range []string{"", strings.Repeat("a", 63), strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		if _, e := NewSubsonicCredentials(service, bad); !errors.Is(e, ErrInvalid) {
			t.Fatal("invalid key accepted")
		}
	}
	c, err := NewSubsonicCredentials(service, key)
	if err != nil {
		t.Fatal(err)
	}
	session := func(protocol string, u User) string {
		t.Helper()
		_, token, e := service.issueSession(ctx, protocol, u)
		if e != nil {
			t.Fatal(e)
		}
		return token
	}
	at, bt, media := session("web", alice), session("web", bob), session("jellyfin", alice)
	for _, bad := range []string{"", media, "invalid"} {
		if _, e := c.Rotate(ctx, bad); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("unauthorized rotation", e)
		}
		if _, e := c.Configured(ctx, bad); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("unauthorized status", e)
		}
		if e := c.Revoke(ctx, bad); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("unauthorized revocation", e)
		}
	}
	checkStatus := func(token string, want bool) {
		t.Helper()
		got, e := c.Configured(ctx, token)
		if e != nil || got != want {
			t.Fatal("incorrect configured state", e)
		}
	}
	read := func(token string) []byte {
		t.Helper()
		a, e := c.access(ctx, token)
		if e != nil {
			t.Fatal(e)
		}
		record, e := c.store.subsonicCredential(ctx, a, subsonicStatus, nil)
		if e != nil {
			t.Fatal(e)
		}
		return record
	}
	checkStatus(at, false)
	secret, e := c.Rotate(ctx, at)
	if e != nil || !digestPattern.MatchString(secret) {
		t.Fatal("rotation failed", e)
	}
	checkStatus(at, true)
	checkStatus(bt, false)
	rec := read(at)
	raw, e := hex.DecodeString(secret)
	if e != nil || !validSubsonicRecord(rec) || bytes.Contains(rec, raw) || bytes.Contains(rec, []byte(secret)) {
		t.Fatal("secret stored in plaintext or malformed record")
	}
	decrypted, e := c.open(alice.ID, rec)
	if e != nil || !bytes.Equal(decrypted, raw) {
		t.Fatal("decryption failed", e)
	}
	clear(decrypted)
	if _, e = c.open(bob.ID, rec); e == nil {
		t.Fatal("cross-account substitution accepted")
	}
	corrupt := append([]byte(nil), rec...)
	corrupt[len(corrupt)-1] ^= 1
	if _, e = c.open(alice.ID, corrupt); e == nil {
		t.Fatal("tampering accepted")
	}
	wrong, e := NewSubsonicCredentials(service, strings.Repeat("cd", 32))
	if e != nil {
		t.Fatal(e)
	}
	if ok, e := wrong.Configured(ctx, at); ok || e == nil {
		t.Fatal("wrong key accepted")
	}
	second, e := c.Rotate(ctx, at)
	if e != nil || second == secret {
		t.Fatal("rotation did not generate a new password", e)
	}
	rec2 := read(at)
	if bytes.Equal(rec, rec2) {
		t.Fatal("rotation did not replace ciphertext")
	}
	plaintext, e := c.open(alice.ID, rec2)
	if e != nil || hex.EncodeToString(plaintext) != second {
		t.Fatal("rotation did not replace secret", e)
	}
	clear(plaintext)
	if _, e = c.Rotate(ctx, bt); e != nil {
		t.Fatal(e)
	}
	checkStatus(bt, true)
	if _, e = service.Resolve(ctx, "jellyfin", media); e != nil {
		t.Fatal("music rotation revoked media session", e)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = open()
	if err != nil {
		t.Fatal(err)
	}
	service = NewService(db)
	c, err = NewSubsonicCredentials(service, key)
	if err != nil {
		t.Fatal(err)
	}
	checkStatus(at, true)
	checkStatus(bt, true)
	if !bytes.Equal(read(at), rec2) {
		t.Fatal("encrypted password was not persisted")
	}
	if e = c.Revoke(ctx, at); e != nil {
		t.Fatal(e)
	}
	if e = c.Revoke(ctx, at); e != nil {
		t.Fatal(e)
	}
	checkStatus(at, false)
	checkStatus(bt, true)
	if _, e = service.Resolve(ctx, "jellyfin", media); e != nil {
		t.Fatal("music revocation revoked media session", e)
	}
	if _, e = c.Rotate(ctx, at); e != nil {
		t.Fatal(e)
	}
	stale, e := c.access(ctx, at)
	if e != nil {
		t.Fatal(e)
	}
	if e = service.Logout(ctx, "web", at); e != nil {
		t.Fatal(e)
	}
	if _, e = c.store.subsonicCredential(ctx, stale, subsonicRevoke, nil); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("transaction accepted logged-out actor", e)
	}
	stale, e = c.access(ctx, bt)
	if e != nil {
		t.Fatal(e)
	}
	bob.Disabled = true
	if _, e = db.Update(ctx, bob); e != nil {
		t.Fatal(e)
	}
	if _, e = c.store.subsonicCredential(ctx, stale, subsonicRotate, rec2); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("transaction accepted disabled actor", e)
	}
	if _, e = c.Rotate(ctx, bt); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("disabled actor rotated password", e)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	if _, e = c.Configured(ctx, at); e == nil {
		t.Fatal("closed database did not fail closed")
	}
}
