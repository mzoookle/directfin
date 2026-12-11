package web

import (
	"directfin/internal/api/subsonic"
	"directfin/internal/identity"
	"directfin/internal/library"
)

// Use the same pinned source for video and music. VideoViewCache intentionally
// omits music on restricted video views, so set it separately from the original
// snapshot. Never mutate a cached view or copy its atomic Store value.
func (b *multiuserBrowser) permissionView(mask identity.LibraryPermissions) (*library.Store, *subsonic.RemoteMusic, bool) {
	x := b.store.Load()
	video := b.videoViews.For(x, mask.Movies(), mask.TV()).Load()
	var remote *subsonic.RemoteMusic
	if b.music && mask.RemoteMusic() {
		remote = b.remote
	}
	music := b.music && (mask.LocalMusic() || remote != nil)
	store := &library.Store{}
	if video != nil {
		out := *video
		out.Music = nil
		if music {
			out.Music = library.MusicView(x, mask.LocalMusic())
		}
		store.Store(&out)
	}
	return store, remote, music
}
