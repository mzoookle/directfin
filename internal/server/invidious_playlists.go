package server

import (
	"context"
	"directfin/internal/api/invidious"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"errors"
)

func (a invidiousAuthorizer) Playlists(ctx context.Context, subject invidious.GrantSubject, change invidiousaccount.PlaylistChange, localEnabled bool) ([]invidiousaccount.Playlist, int) {
	rows, err := a.credentials.Playlists(ctx, subject.UserID, subject.Revision, subject.Digest, change, localEnabled)
	if errors.Is(err, identity.ErrConflict) {
		return nil, 409
	}
	if errors.Is(err, identity.ErrNotFound) {
		return nil, 404
	}
	return rows, invidiousAuthStatus(err)
}
