package identity

import (
	"context"
	"directfin/internal/invidiousaccount"
)

// WebPlaylists shares the native API store, but checks the exact browser session
// inside the transaction. Web YouTube never exposes synthetic local tracks.
func (s *InvidiousCredentials) WebPlaylists(ctx context.Context, token string, change invidiousaccount.PlaylistChange) ([]invidiousaccount.Playlist, error) {
	if !change.Valid() || change.Op == "reorder" || (change.Op == "add" && (invidiousaccount.LocalVideo(change.Entry.VideoID) || !change.Entry.Listed)) {
		return nil, ErrInvalid
	}
	a, err := s.access(ctx, token)
	if err != nil {
		return nil, err
	}
	store, ok := s.store.(invidiousPlaylistStore)
	if !ok {
		return nil, ErrInvalid
	}
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return store.invidiousPlaylists(ctx, invidiousPlaylistRequest{invidiousHistoryRequest: invidiousHistoryRequest{id: a.userID, op: change.Op, web: &a}, change: change})
}
