package identity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func sessionContract(t *testing.T, open func() (Store, error)) {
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
		u.PasswordHash, e = HashPassword("a unique test password")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Create(ctx, u); e != nil {
			t.Fatal(e)
		}
		return u
	}
	a, b := makeUser("alice"), makeUser("bob")
	svc := NewService(db)
	now := time.Now().Truncate(time.Second)
	svc.now = func() time.Time { return now }
	login := func(protocol string, u User) string {
		t.Helper()
		p, token, e := svc.Login(ctx, protocol, u.Username, "a unique test password")
		if e != nil || p.ID != u.ID || token == "" {
			t.Fatalf("login failed: %v", e)
		}
		return token
	}
	reject := func(protocol, token string) {
		t.Helper()
		if _, e := svc.Resolve(ctx, protocol, token); !errors.Is(e, ErrUnauthorized) {
			t.Fatalf("expected unauthorized, got %v", e)
		}
	}
	for _, u := range []string{"missing-" + a.ID, a.Username} {
		if _, _, e := svc.Login(ctx, "jellyfin", u, "a wrong test password"); !errors.Is(e, ErrUnauthorized) {
			t.Fatalf("bad password accepted: %v", e)
		}
	}
	at, at2, bt, emby := login("jellyfin", a), login("jellyfin", a), login("jellyfin", b), login("emby", a)
	if at == at2 {
		t.Fatal("tokens must be independent")
	}
	web := login("web", a)
	web2 := login("web", b)
	_, webDigest, _ := parseToken(web)
	webRec, e := db.BySession(ctx, a.ID, webDigest)
	if e != nil || webRec.Protocol != "web" || webRec.Expires != now.Add(WebSessionTTL).Unix() {
		t.Fatal("web session lifetime or scope")
	}
	reject("web", at)
	reject("web", emby)
	reject("jellyfin", web)
	reject("emby", web)
	grants, e := NewPlaybackGrants(svc, strings.Repeat("s", 32))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = grants.Issue(ctx, "web", web, strings.Repeat("a", 32), strings.Repeat("b", 32)); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("web session issued media grant")
	}
	if e = svc.Logout(ctx, "web", at); e != nil {
		t.Fatal(e)
	}
	if _, e = svc.Resolve(ctx, "jellyfin", at); e != nil {
		t.Fatal("web logout revoked media token")
	}
	if e = svc.Logout(ctx, "web", web); e != nil {
		t.Fatal(e)
	}
	reject("web", web)
	now = now.Add(WebSessionTTL)
	reject("web", web2)
	if _, e = svc.Resolve(ctx, "jellyfin", bt); e != nil {
		t.Fatal("media session expired with web session")
	}
	now = now.Add(-WebSessionTTL) // Restore the fixture clock for the existing media tests.
	web3 := login("web", a)

	id, digest, ok := parseToken(at)
	if !ok || id != a.ID || strings.Contains(at, digest) {
		t.Fatal("token encoding")
	}
	stored, e := db.BySession(ctx, id, digest)
	if e != nil || stored.Digest != digest || stored.Protocol != "jellyfin" {
		t.Fatalf("token record: %v", e)
	}
	if _, e = db.BySession(ctx, b.ID, digest); !errors.Is(e, ErrNotFound) {
		t.Fatalf("cross-user lookup: %v", e)
	}
	reject("emby", at)
	reject("jellyfin", emby)
	reject("jellyfin", at[:len(at)-1])
	reject("jellyfin", "df2."+b.ID+at[36:])
	if e = svc.Logout(ctx, "emby", at); e != nil {
		t.Fatal(e)
	}
	if p, e := svc.Resolve(ctx, "jellyfin", at); e != nil || p.ID != a.ID {
		t.Fatalf("cross-protocol revoke: %v", e)
	}
	if e = svc.Logout(ctx, "jellyfin", at); e != nil {
		t.Fatal(e)
	}
	reject("jellyfin", at)
	if p, e := svc.Resolve(ctx, "jellyfin", at2); e != nil || p.ID != a.ID {
		t.Fatalf("second token revoked: %v", e)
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
	svc.now = func() time.Time { return now }
	if p, e := svc.Resolve(ctx, "jellyfin", bt); e != nil || p.ID != b.ID {
		t.Fatalf("persistence: %v", e)
	}
	if p, e := svc.Resolve(ctx, "web", web3); e != nil || p.ID != a.ID {
		t.Fatal("web session did not persist")
	}
	a.Disabled = true
	a, e = db.Update(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	reject("jellyfin", at2)
	reject("emby", emby)
	reject("web", web3)
	if _, _, e := svc.Login(ctx, "jellyfin", a.Username, "a unique test password"); !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("disabled login: %v", e)
	}
	a.Disabled = false
	a, e = db.Update(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	reject("jellyfin", at2)
	fresh := login("jellyfin", a)
	a.PasswordHash, e = HashPassword("a changed test password")
	if e != nil {
		t.Fatal(e)
	}
	a, e = db.Update(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	reject("jellyfin", fresh)
	if _, _, e := svc.Login(ctx, "jellyfin", a.Username, "a unique test password"); !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("old password accepted: %v", e)
	}
	if _, _, e := svc.Login(ctx, "jellyfin", a.Username, "a changed test password"); e != nil {
		t.Fatal(e)
	}
	now = now.Add(sessionTTL)
	reject("jellyfin", bt)
	// Fill the per-user quota directly, then race two issuers for the final slot.
	// The first insert also prunes old revisions and expired sessions.
	record := func(n int) Session {
		return Session{UserID: b.ID, Digest: fmt.Sprintf("%064x", n), Protocol: "jellyfin", Revision: b.Revision, Expires: now.Unix() + 60}
	}
	for i := 1; i < maxSessions; i++ {
		if e = db.CreateSession(ctx, record(i), now.Unix()); e != nil {
			t.Fatal(e)
		}
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := maxSessions; i <= maxSessions+1; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results <- db.CreateSession(ctx, record(i), now.Unix()) }(i)
	}
	wg.Wait()
	close(results)
	success, limited := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, ErrSessionLimit) {
			limited++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || limited != 1 {
		t.Fatal("session cap race")
	}
	b.DisplayName = "updated"
	b, e = db.Update(ctx, b)
	if e != nil {
		t.Fatal(e)
	}
	stale := record(100)
	stale.Revision--
	if e = db.CreateSession(ctx, stale, now.Unix()); !errors.Is(e, ErrConflict) {
		t.Fatalf("stale revision: %v", e)
	}
	if e = db.CreateSession(ctx, record(101), now.Unix()); e != nil {
		t.Fatalf("prune after revision: %v", e)
	}
	// Saturate the process-local hash semaphore and the login budget without hashing.
	svc.slots <- struct{}{}
	svc.slots <- struct{}{}
	if _, _, e := svc.Login(ctx, "jellyfin", b.Username, "a unique test password"); !errors.Is(e, ErrBusy) {
		t.Fatalf("hash limit: %v", e)
	}
	<-svc.slots
	<-svc.slots
	svc.credits = 0
	svc.last = now
	if _, _, e := svc.Login(ctx, "jellyfin", b.Username, "a unique test password"); !errors.Is(e, ErrBusy) {
		t.Fatalf("rate limit: %v", e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	if _, e = svc.Resolve(ctx, "jellyfin", bt); e == nil {
		t.Fatal("closed database accepted token")
	}
}
func TestBoltSessions(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(dir, "users.db")
	sessionContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestPostgresSessions(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a dedicated disposable test database")
	}
	sessionContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func TestBoltV1Migration(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(dir, "users.db")
	old, e := bolt.Open(file, 0600, nil)
	if e != nil {
		t.Fatal(e)
	}
	u, e := NewUser("existing", "Existing", RoleAdmin)
	if e != nil {
		t.Fatal(e)
	}
	e = old.Update(func(tx *bolt.Tx) error {
		m, e := tx.CreateBucket(metadataBucket)
		if e != nil {
			return e
		}
		if e = m.Put([]byte("version"), []byte("1")); e != nil {
			return e
		}
		users, e := tx.CreateBucket(usersBucket)
		if e != nil {
			return e
		}
		if e = writeBoltUser(users, u); e != nil {
			return e
		}
		names, e := tx.CreateBucket(namesBucket)
		if e != nil {
			return e
		}
		return names.Put([]byte(u.Username), []byte(u.ID))
	})
	closeErr := old.Close()
	if e != nil {
		t.Fatal(e)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	db, e := OpenBolt(context.Background(), file)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	got, e := db.ByID(context.Background(), u.ID)
	if e != nil || got != u {
		t.Fatalf("migration lost account: %v", e)
	}
	e = db.(*boltStore).db.View(func(tx *bolt.Tx) error {
		if string(tx.Bucket(metadataBucket).Get([]byte("version"))) != "13" ||
			tx.Bucket(sessionsBucket) == nil ||
			tx.Bucket(invidiousBucket) == nil ||
			tx.Bucket(invidiousHistoryBucket) == nil ||
			tx.Bucket(invidiousSubscriptionsBucket) == nil ||
			tx.Bucket(invidiousPlaylistsBucket) == nil ||
			tx.Bucket(invidiousProgressBucket) == nil ||
			tx.Bucket(invidiousWatchLaterBucket) == nil {
			return errors.New("schema not upgraded")
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
