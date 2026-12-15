package identity

import (
	"context"
	"crypto/sha256"
	"directfin/internal/invidiousaccount"
	"errors"
	bolt "go.etcd.io/bbolt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInvidiousPlaylistsBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	playlistsStoreContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestInvidiousPlaylistsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	playlistsStoreContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func playlistsStoreContract(t *testing.T, open func() (Store, error)) {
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
	account := func() (User, string, string) {
		t.Helper()
		u, e := NewUser("playlist", "Playlist", RoleAdmin)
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
		key, e := c.Rotate(ctx, token)
		if e != nil {
			t.Fatal(e)
		}
		return u, token, key
	}
	a, token, key := account()
	b, _, other := account()
	id := "IVPLdf" + strings.Repeat("a", 32)
	local := invidiousaccount.Entry{ID: strings.Repeat("b", 32), VideoID: "df12345678B", Title: "Owned", Duration: 120}
	remote := invidiousaccount.Entry{ID: strings.Repeat("c", 32), VideoID: "abcdefghijk", Title: "Remote", Duration: 120, Listed: true}
	run := func(u User, k string, change invidiousaccount.PlaylistChange, enabled bool, wantErr error) []invidiousaccount.Playlist {
		t.Helper()
		got, e := c.Playlists(ctx, u.ID, u.Revision, sha256.Sum256([]byte(k)), change, enabled)
		if !errors.Is(e, wantErr) {
			t.Fatalf("%s: %v want %v", change.Op, e, wantErr)
		}
		return got
	}
	run(a, key, invidiousaccount.PlaylistChange{Op: "create", ID: id, Title: "Favorites", Updated: 1}, true, nil)
	run(a, key, invidiousaccount.PlaylistChange{Op: "add", ID: id, Entry: local, Updated: 2}, false, ErrInvidiousDenied)
	run(a, key, invidiousaccount.PlaylistChange{Op: "add", ID: id, Entry: local, Updated: 2}, true, nil)
	run(a, key, invidiousaccount.PlaylistChange{Op: "add", ID: id, Entry: remote, Updated: 3}, true, nil)
	get := invidiousaccount.PlaylistChange{Op: "get", ID: id}
	list := invidiousaccount.PlaylistChange{Op: "list"}
	laterGet := invidiousaccount.PlaylistChange{Op: "get", WatchLater: true}
	laterAdd := invidiousaccount.PlaylistChange{Op: "add", WatchLater: true, Entry: remote, Updated: 3}
	laterRemove := invidiousaccount.PlaylistChange{Op: "remove", WatchLater: true, VideoID: remote.VideoID, Updated: 4}
	if got := run(a, key, laterGet, true, nil); len(got) != 1 || len(got[0].Entries) != 0 {
		t.Fatal(got)
	}
	run(a, key, laterAdd, true, nil)
	run(a, key, laterAdd, true, nil)
	if got := run(a, key, laterGet, true, nil); len(got) != 1 || len(got[0].Entries) != 1 || got[0].Entries[0] != remote {
		t.Fatal(got)
	}
	if got := run(b, other, laterGet, true, nil); len(got) != 1 || len(got[0].Entries) != 0 {
		t.Fatal(got)
	}
	if got := run(a, key, list, true, nil); len(got) != 1 || got[0].ID != id {
		t.Fatal(got)
	}
	if got := run(a, key, get, false, nil); len(got) != 1 || len(got[0].Entries) != 1 || got[0].Entries[0] != remote {
		t.Fatal(got)
	}
	if got := run(b, other, list, true, nil); len(got) != 0 {
		t.Fatal(got)
	}
	run(b, other, get, true, ErrNotFound)
	run(b, other, invidiousaccount.PlaylistChange{Op: "delete", ID: id}, true, ErrNotFound)
	rename := invidiousaccount.PlaylistChange{Op: "rename", ID: id, Title: "Renamed", Updated: 4}
	reorder := invidiousaccount.PlaylistChange{Op: "reorder", ID: id, ExpectedOrder: []string{local.ID, remote.ID}, Order: []string{remote.ID, local.ID}, Updated: 5}
	run(b, other, rename, true, ErrNotFound)
	run(b, other, reorder, true, ErrNotFound)
	run(a, key, rename, true, nil)
	run(a, key, reorder, false, ErrInvidiousDenied)
	// Two devices racing with the same observed order must not both commit.
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, e := c.Playlists(ctx, a.ID, a.Revision, sha256.Sum256([]byte(key)), reorder, true)
			results <- e
		}()
	}
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, ErrConflict)) || (second == nil && errors.Is(first, ErrConflict))) {
		t.Fatalf("concurrent reorder: %v, %v", first, second)
	}
	run(a, key, reorder, true, ErrConflict)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = open()
	if err != nil {
		t.Fatal(err)
	}
	svc = NewService(db)
	c, err = NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	if got := run(a, key, get, true, nil); len(got) != 1 || len(got[0].Entries) != 2 || got[0].Title != "Renamed" || got[0].Entries[0] != remote || got[0].Entries[1] != local {
		t.Fatal(got)
	}
	if got := run(a, key, laterGet, true, nil); len(got) != 1 || len(got[0].Entries) != 1 || got[0].Entries[0] != remote {
		t.Fatal(got)
	}
	rotated, err := c.Rotate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	run(a, key, get, true, ErrUnauthorized)
	run(a, key, laterGet, true, ErrUnauthorized)
	if got := run(a, rotated, laterGet, true, nil); len(got) != 1 || len(got[0].Entries) != 1 {
		t.Fatal(got)
	}
	run(a, rotated, laterRemove, true, nil)
	run(a, rotated, laterRemove, true, nil)
	if got := run(a, rotated, laterGet, true, nil); len(got) != 1 || len(got[0].Entries) != 0 {
		t.Fatal(got)
	}
	run(a, rotated, invidiousaccount.PlaylistChange{Op: "remove", ID: id, EntryID: local.ID, Updated: 4}, true, nil)
	if got := run(a, rotated, get, true, nil); len(got) != 1 || len(got[0].Entries) != 1 || got[0].Entries[0] != remote {
		t.Fatal(got)
	}
	run(a, rotated, invidiousaccount.PlaylistChange{Op: "delete", ID: id}, true, nil)
	run(a, rotated, get, true, ErrNotFound)
}

func TestInvidiousPlaylistsBoltV10Migration(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	u, err := NewUser("plmigration", "Playlist migration", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	svc := NewService(db)
	c, err := NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := svc.issueSession(ctx, "web", u)
	if err != nil {
		t.Fatal(err)
	}
	key, err := c.Rotate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(key))
	if _, err = c.History(ctx, u.ID, u.Revision, digest, "add", "abcdefghijk", true); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Subscriptions(ctx, u.ID, u.Revision, digest, "add", invidiousaccount.Subscription{Author: "Remote", AuthorID: "UCabcdefghijklmnopqrstuv"}, true); err != nil {
		t.Fatal(err)
	}
	if err = db.(*boltStore).db.Update(func(tx *bolt.Tx) error {
		if e := tx.DeleteBucket(invidiousPlaylistsBucket); e != nil {
			return e
		}
		return tx.Bucket(metadataBucket).Put([]byte("version"), []byte("10"))
	}); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = OpenBolt(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	c, err = NewInvidiousCredentials(NewService(db))
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.History(ctx, u.ID, u.Revision, digest, "list", "", true)
	if err != nil || !reflect.DeepEqual(got, []string{"abcdefghijk"}) {
		t.Fatal(got, err)
	}
	rows, err := c.Subscriptions(ctx, u.ID, u.Revision, digest, "list", invidiousaccount.Subscription{}, true)
	if err != nil || len(rows) != 1 || rows[0].Author != "Remote" {
		t.Fatal(rows, err)
	}
	rows2, err := c.Playlists(ctx, u.ID, u.Revision, digest, invidiousaccount.PlaylistChange{Op: "list"}, true)
	if err != nil || len(rows2) != 0 {
		t.Fatal(rows2, err)
	}
}
