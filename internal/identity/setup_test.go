package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const setupTestToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func setupContract(t *testing.T, db Store) {
	t.Helper()
	ctx := context.Background()
	svc := NewService(db)
	setup, err := NewSetup(svc, setupTestToken)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := setup.Available(ctx); err != nil || !ok {
		t.Fatal("fresh store unavailable", err)
	}
	if err := setup.Create(ctx, strings.Repeat("f", 64), "bad", "test password 123"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("wrong token", err)
	}
	if err := setup.Create(ctx, setupTestToken, "bad", "short"); !errors.Is(err, ErrInvalid) {
		t.Fatal("short password", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, name := range []string{"first", "second"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			results <- setup.Create(ctx, setupTestToken, name, "test password 123")
		}(name)
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal("setup race", success, conflict)
	}
	if ok, err := setup.Available(ctx); err != nil || ok {
		t.Fatal("setup remained open", err)
	}
	for _, name := range []string{"first", "second"} {
		u, e := db.ByUsername(ctx, name)
		if errors.Is(e, ErrNotFound) {
			continue
		}
		if e != nil || u.Role != RoleAdmin || !VerifyPassword(u.PasswordHash, "test password 123") {
			t.Fatal("incorrect initial account", e)
		}
		p, token, e := svc.Login(ctx, "web", name, "test password 123")
		if e != nil || token == "" || p.Role != RoleAdmin {
			t.Fatal("admin login", e)
		}
	}
	if err := setup.Create(ctx, setupTestToken, "third", "test password 123"); !errors.Is(err, ErrConflict) {
		t.Fatal("repeat setup", err)
	}
}

func TestSetupBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.db")
	db, err := OpenBolt(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	setupContract(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenBolt(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := NewSetup(NewService(db), setupTestToken)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Available(context.Background()); err != nil || ok {
		t.Fatal("setup reopened after restart", err)
	}
}

// The normal test database contains users from unrelated tests. Isolate this
// contract in a new randomly named schema; never delete or truncate other rows.
func TestSetupPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	owner := stdlib.OpenDB(*cfg)
	defer owner.Close()
	u, err := NewUser("schema", "", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	schema := "df_setup_" + u.ID
	if _, err = owner.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal("create isolated test schema", err)
	}
	defer func() {
		if _, err := owner.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error("cleanup isolated schema", err)
		}
	}()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(4)
	if err := migratePostgres(ctx, db); err != nil {
		t.Fatal(err)
	}
	setupContract(t, &postgresStore{db})
	// Exactly one initial account may have been committed.
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM directfin_identity_users").Scan(&count); err != nil || count != 1 {
		t.Fatal("unexpected account count", count, err)
	}
}

func TestSetupExistingAccountBolt(t *testing.T) {
	for _, oidc := range []bool{false, true} {
		t.Run(map[bool]string{false: "CLI", true: "OIDC"}[oidc], func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			db, err := OpenBolt(ctx, filepath.Join(dir, "identity.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			u, err := NewUser("existing", "Existing", RoleMember)
			if err != nil {
				t.Fatal(err)
			}
			if oidc {
				err = db.(OIDCStore).CreateOIDCUser(ctx, OIDCKey{"https://idp.example.test/realms/test", "subject"}, u)
			} else {
				u.Disabled = true
				err = db.Create(ctx, u)
			}
			if err != nil {
				t.Fatal(err)
			}
			s, err := NewSetup(NewService(db), setupTestToken)
			if err != nil {
				t.Fatal(err)
			}
			if ok, err := s.Available(ctx); err != nil || ok {
				t.Fatal("existing account allowed setup", err)
			}
			if err := s.Create(ctx, setupTestToken, "admin", "test password 123"); !errors.Is(err, ErrConflict) {
				t.Fatal("existing account bypass", err)
			}
		})
	}
}
