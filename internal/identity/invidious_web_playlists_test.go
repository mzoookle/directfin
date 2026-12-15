package identity

import (
	"context"
	"crypto/sha256"
	"directfin/internal/invidiousaccount"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWebPlaylistsBolt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "identity.db")
	if err := os.Chmod(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	webPlaylistContract(t, func() (Store, error) { return OpenBolt(context.Background(), file) })
}
func TestWebPlaylistsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	webPlaylistContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func webPlaylistContract(t *testing.T, open func() (Store, error)) {
	ctx := context.Background()
	db, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(db)
	c, err := NewInvidiousCredentials(svc)
	if err != nil {
		t.Fatal(err)
	}
	account := func() (User, string) {
		t.Helper()
		u, e := NewUser("webplaylist", "Web Playlist", RoleAdmin)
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
	u, token := account()
	_, other := account()
	const id = "IVPLdf0123456789abcdef0123456789abcdef"
	create := invidiousaccount.PlaylistChange{Op: "create", ID: id, Title: "Web list", Updated: 1}
	if _, err = c.WebPlaylists(ctx, token, create); err != nil {
		t.Fatal("no-key create", err)
	}
	get := invidiousaccount.PlaylistChange{Op: "get", ID: id}
	if _, err = c.WebPlaylists(ctx, other, get); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-account read", err)
	}
	key, err := c.Rotate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(key))
	api := func(change invidiousaccount.PlaylistChange) []invidiousaccount.Playlist {
		t.Helper()
		rows, e := c.Playlists(ctx, u.ID, u.Revision, digest, change, true)
		if e != nil {
			t.Fatal(e)
		}
		return rows
	}
	if rows := api(get); len(rows) != 1 || rows[0].Title != "Web list" {
		t.Fatal("API cannot see Web playlist", rows)
	}
	remote := invidiousaccount.Entry{ID: "0123456789abcdef0123456789abcdef", VideoID: "abcdefghijk", Title: "Remote", Author: "Channel", Listed: true}
	add := invidiousaccount.PlaylistChange{Op: "add", ID: id, Entry: remote, Updated: 2}
	if _, err = c.WebPlaylists(ctx, token, add); err != nil {
		t.Fatal(err)
	}
	local := invidiousaccount.Entry{ID: "1123456789abcdef0123456789abcdef", VideoID: "df12345678B", Title: "Local", Author: "Artist"}
	add.Entry = local
	api(add)
	rows, err := c.WebPlaylists(ctx, token, get)
	if err != nil || len(rows) != 1 || len(rows[0].Entries) != 1 || rows[0].Entries[0] != remote {
		t.Fatal("filtered view", rows, err)
	}
	del := invidiousaccount.PlaylistChange{Op: "delete", ID: id}
	if _, err = c.WebPlaylists(ctx, token, del); !errors.Is(err, ErrInvidiousDenied) {
		t.Fatal("mixed playlist deletion", err)
	}
	if _, err = c.WebPlaylists(ctx, token, invidiousaccount.PlaylistChange{Op: "remove", ID: id, EntryID: remote.ID, Updated: 3}); err != nil {
		t.Fatal(err)
	}
	if rows := api(get); len(rows[0].Entries) != 1 || rows[0].Entries[0] != local {
		t.Fatal("local entry lost", rows)
	}
	watchGet := invidiousaccount.PlaylistChange{Op: "get", WatchLater: true}
	watchAdd := invidiousaccount.PlaylistChange{Op: "add", WatchLater: true, Entry: remote, Updated: 5}
	if _, err = c.WebPlaylists(ctx, token, watchAdd); err != nil {
		t.Fatal("web Watch Later save", err)
	}
	if rows := api(watchGet); len(rows) != 1 || len(rows[0].Entries) != 1 || rows[0].Entries[0] != remote {
		t.Fatal("native cannot see Web Watch Later", rows)
	}
	if rows, e := c.WebPlaylists(ctx, other, watchGet); e != nil || len(rows) != 1 || len(rows[0].Entries) != 0 {
		t.Fatal("cross-account Watch Later", rows, e)
	}
	watchRemove := invidiousaccount.PlaylistChange{Op: "remove", WatchLater: true, VideoID: remote.VideoID, Updated: 6}
	api(watchRemove)
	if rows, e := c.WebPlaylists(ctx, token, watchGet); e != nil || len(rows) != 1 || len(rows[0].Entries) != 0 {
		t.Fatal("Web cannot see native removal", rows, e)
	}
	api(watchAdd)
	if _, err = c.WebPlaylists(ctx, token, watchRemove); err != nil {
		t.Fatal("web Watch Later removal", err)
	}
	if rows := api(watchGet); len(rows) != 1 || len(rows[0].Entries) != 0 {
		t.Fatal("native cannot see Web removal", rows)
	}
	if err = svc.Logout(ctx, "web", token); err != nil {
		t.Fatal(err)
	}
	if _, err = c.WebPlaylists(ctx, token, get); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("revoked session", err)
	}
	if _, err = c.WebPlaylists(ctx, token, watchAdd); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("revoked Watch Later mutation", err)
	}
}
