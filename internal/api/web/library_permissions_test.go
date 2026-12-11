package web

import (
	"directfin/internal/api/subsonic"
	"directfin/internal/identity"
	"directfin/internal/library"
	"testing"
)

func TestBrowserPermissionViews(t *testing.T) {
	store := &library.Store{}
	x := &library.Index{Items: map[string]*library.Item{"movie": {ID: "movie", Type: "Movie"}, "tv": {ID: "tv", Type: "Series"}}, Music: &library.Music{Tracks: map[string]*library.Track{"track": {ID: "track"}}}}
	store.Store(x)
	remote := &subsonic.RemoteMusic{}
	b := &multiuserBrowser{store: store, music: true, remote: remote}
	for mask := identity.LibraryPermissions(0); mask <= identity.LibraryAll; mask++ {
		v, r, m := b.permissionView(mask)
		if m != (mask.LocalMusic() || mask.RemoteMusic()) || (r == remote) != mask.RemoteMusic() {
			t.Fatalf("wrong music flags %d", mask)
		}
		y := v.Load()
		if (y.Items["movie"] != nil) != mask.Movies() || (y.Items["tv"] != nil) != mask.TV() {
			t.Fatalf("wrong video view %d", mask)
		}
		if (y.Music != nil && y.Music.Tracks["track"] != nil) != mask.LocalMusic() {
			t.Fatalf("wrong local view %d", mask)
		}
	}
	if len(x.Items) != 2 || len(x.Music.Tracks) != 1 {
		t.Fatal("source mutated")
	}
	// A permission is not a global feature toggle.
	b.remote = nil
	_, r, m := b.permissionView(identity.LibraryRemoteMusic)
	if r != nil || m {
		t.Fatal("remote feature resurrected")
	}
	b.music = false
	v, r, m := b.permissionView(identity.LibraryAll)
	if r != nil || m || v.Load().Music != nil {
		t.Fatal("music feature resurrected")
	}
}
