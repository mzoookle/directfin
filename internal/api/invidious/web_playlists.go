package invidious

import (
	"directfin/internal/invidiousaccount"
	"net/http"
)

func (a *Adapter) WebPlaylistsEnabled() bool { _, ok := a.history.(PlaylistBackend); return ok }

// The shared playlist metadata resolver already validates public remote videos
// and assigns a fresh occurrence ID. Do not admit synthetic music IDs here.
func (a *Adapter) WebPlaylistEntry(r *http.Request, id string) (invidiousaccount.Entry, int) {
	if !a.WebPlaylistsEnabled() {
		return invidiousaccount.Entry{}, 404
	}
	if !webVideoID(id) {
		return invidiousaccount.Entry{}, 400
	}
	e, status := a.playlistEntry(r, GrantSubject{}, id)
	if status != 0 {
		return invidiousaccount.Entry{}, status
	}
	return e, 200
}
