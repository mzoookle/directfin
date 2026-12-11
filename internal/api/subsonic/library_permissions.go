package subsonic

import (
	"directfin/internal/identity"
	"directfin/internal/library"
)

// permissionView is request-local; it never modifies the shared adapter or
// provider. Removing the provider blocks all indirect remote catalog calls.
func (a *Adapter) permissionView(mask identity.LibraryPermissions) *Adapter {
	x := a.Store.Load()
	store := &library.Store{}
	if x != nil {
		store.Store(&library.Index{Music: library.MusicView(x, mask.LocalMusic())})
	}
	view := &Adapter{Store: store}
	if mask.RemoteMusic() {
		view.Remote = a.Remote
	}
	if mask.LocalMusic() {
		view.ScanStatus = a.ScanStatus
	}
	return view
}

func (a *Adapter) permittedTrack(id string) bool {
	x := a.Store.Load()
	return (x != nil && x.Music != nil && x.Music.Tracks[id] != nil) || (a.Remote != nil && IsRemoteTrack(id))
}
