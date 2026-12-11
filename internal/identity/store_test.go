package identity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testStore(t *testing.T, open func() (Store, error)) {
	t.Helper()
	ctx := context.Background()
	s, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			_ = s.Close()
		}
	}()
	a, err := NewUser("  Alice  ", "Alice", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	// A unique suffix permits repeated runs against a dedicated PostgreSQL test database.
	a.Username += "-" + a.ID
	a.PasswordHash, err = HashPassword("unique test password")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(ctx, a); err != nil {
		t.Fatal(err)
	}
	b, err := NewUser(a.Username, "Duplicate", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username: %v", err)
	}
	b.Username = "other-" + b.ID
	b.ID = a.ID
	if err = s.Create(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate id: %v", err)
	}
	got, err := s.ByUsername(ctx, " "+strings.ToUpper(a.Username)+" ")
	if err != nil || got != a {
		t.Fatalf("username lookup failed: %v", err)
	}
	got, err = s.ByID(ctx, a.ID)
	if err != nil || got != a {
		t.Fatalf("id lookup failed: %v", err)
	}
	if _, err = s.ByID(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	renamed := a
	renamed.Username = "other-" + a.ID
	if _, err = s.Update(ctx, renamed); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rename: %v", err)
	}
	changed := a
	changed.DisplayName = "Changed"
	changed.Disabled = true
	updated, err := s.Update(ctx, changed)
	if err != nil || updated.Revision != 2 || !updated.Disabled {
		t.Fatalf("update: %v", err)
	}
	if _, err = s.Update(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	// Two simultaneous updates of the same revision must not both succeed.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, name := range []string{"first", "second"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			u := updated
			u.DisplayName = name
			_, err := s.Update(ctx, u)
			results <- err
		}(name)
	}
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatal("concurrent update contract violated")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s = nil
	s, err = open()
	if err != nil {
		t.Fatal(err)
	}
	got, err = s.ByID(ctx, a.ID)
	if err != nil || got.Revision != 3 || !got.Disabled || got.PasswordHash != a.PasswordHash {
		t.Fatalf("reopen persistence failed: %v", err)
	}
	raw, err := json.Marshal(got)
	if err != nil || strings.Contains(string(raw), got.PasswordHash) || strings.Contains(string(raw), "passwordHash") {
		t.Fatal("public JSON exposes password hash")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.ByID(canceled, a.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lookup: %v", err)
	}
}
func TestBoltContract(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "users.db")
	testStore(t, func() (Store, error) { return OpenBolt(context.Background(), filename) })
	fi, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatal("database permissions")
	}
}
func TestPostgresContract(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a dedicated disposable test database")
	}
	testStore(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func TestPasswords(t *testing.T) {
	p := "unique test password"
	a, e := HashPassword(p)
	if e != nil {
		t.Fatal(e)
	}
	b, e := HashPassword(p)
	if e != nil || a == b {
		t.Fatal("password salts must differ")
	}
	if !VerifyPassword(a, p) || VerifyPassword(a, "different password") || VerifyPassword("bad hash", p) || VerifyPassword("", p) {
		t.Fatal("password verification")
	}
	if _, e = HashPassword("short"); !errors.Is(e, ErrInvalid) {
		t.Fatal("short password accepted")
	}
}
func TestUserValidation(t *testing.T) {
	for _, name := range []string{"", "bad username", "../x", "é"} {
		if _, e := NewUser(name, "", RoleMember); !errors.Is(e, ErrInvalid) {
			t.Fatalf("invalid username accepted: %s", name)
		}
	}
	if _, e := NewUser("valid", "", Role("owner")); !errors.Is(e, ErrInvalid) {
		t.Fatal("invalid role accepted")
	}
}
