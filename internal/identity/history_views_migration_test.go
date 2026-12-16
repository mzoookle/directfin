package identity

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	bolt "go.etcd.io/bbolt"
)

// Seed a v13-compatible untagged record, then reopen through the real upgrader.
func TestHistoryViewMigration(t *testing.T) {
	ctx := context.Background()
	for _, driver := range []string{"Bolt", "Postgres"} {
		t.Run(driver, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.db")
			if err := os.Chmod(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			open := func() Store {
				var db Store
				var err error
				if driver == "Postgres" {
					dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
					if dsn == "" {
						t.Skip("requires disposable PostgreSQL")
					}
					db, err = OpenPostgres(ctx, dsn)
				} else {
					db, err = OpenBolt(ctx, path)
				}
				if err != nil {
					t.Fatal(err)
				}
				return db
			}
			db := open()
			defer func() {
				if db != nil {
					db.Close()
				}
			}()
			u, err := NewUser("migration", "Migration", RoleAdmin)
			if err != nil {
				t.Fatal(err)
			}
			u.Username += "-" + u.ID
			if err = db.Create(ctx, u); err != nil {
				t.Fatal(err)
			}
			svc := NewService(db)
			_, token, err := svc.issueSession(ctx, "web", u)
			if err != nil {
				t.Fatal(err)
			}
			const legacy = `["abcdefghijk","ABCDEFGHIJK"]`
			switch store := db.(type) {
			case *boltStore:
				err = store.db.Update(func(tx *bolt.Tx) error {
					if e := tx.Bucket(metadataBucket).Put([]byte("version"), []byte("13")); e != nil {
						return e
					}
					return tx.Bucket(invidiousHistoryBucket).Put([]byte(u.ID), []byte(legacy))
				})
			case *postgresStore:
				if _, err = store.db.ExecContext(ctx, "INSERT INTO directfin_identity_invidious_history(user_id,data) VALUES ($1,$2)", u.ID, []byte(legacy)); err == nil {
					_, err = store.db.ExecContext(ctx, "UPDATE directfin_identity_schema SET version=13 WHERE singleton")
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			db = nil
			db = open()
			c, err := NewInvidiousCredentials(NewService(db))
			if err != nil {
				t.Fatal(err)
			}
			for view, want := range map[string][]string{"video": {"abcdefghijk", "ABCDEFGHIJK"}, "music": {}, "combined": {"abcdefghijk", "ABCDEFGHIJK"}} {
				got, err := c.WebHistoryForView(ctx, token, "list", "", view)
				if err != nil || !slices.Equal(got, want) {
					t.Fatal(view, got, err)
				}
			}
		})
	}
}
