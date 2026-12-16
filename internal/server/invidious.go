package server

import (
	"context"
	"crypto/sha256"
	"directfin/internal/api/invidious"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"directfin/internal/musiccatalog"
	"errors"
)

type invidiousAuthorizer struct {
	credentials *identity.InvidiousCredentials
}

func invidiousAuthStatus(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, identity.ErrUnauthorized), errors.Is(err, identity.ErrNotFound):
		return 401
	case errors.Is(err, identity.ErrInvidiousDenied):
		return 403
	case errors.Is(err, identity.ErrBusy):
		return 429
	default:
		return 503
	}
}
func (a invidiousAuthorizer) Authorize(ctx context.Context, key string) (invidious.GrantSubject, int) {
	p, err := a.credentials.Authenticate(ctx, key)
	if err != nil {
		return invidious.GrantSubject{}, invidiousAuthStatus(err)
	}
	return invidious.GrantSubject{UserID: p.ID, Revision: p.Revision, Digest: sha256.Sum256([]byte(key))}, 0
}
func (a invidiousAuthorizer) Validate(ctx context.Context, subject invidious.GrantSubject) int {
	_, err := a.credentials.ValidateGrant(ctx, subject.UserID, subject.Revision, subject.Digest)
	return invidiousAuthStatus(err)
}
func (a invidiousAuthorizer) LocalMusicAllowed(ctx context.Context, subject invidious.GrantSubject) int {
	_, err := a.credentials.ValidateLocalGrant(ctx, subject.UserID, subject.Revision, subject.Digest)
	return invidiousAuthStatus(err)
}

func (a invidiousAuthorizer) History(ctx context.Context, subject invidious.GrantSubject, op, videoID string, localEnabled bool, view string) ([]string, int) {
	ids, err := a.credentials.HistoryForView(ctx, subject.UserID, subject.Revision, subject.Digest, op, videoID, localEnabled, view)
	return ids, invidiousAuthStatus(err)
}

func (a invidiousAuthorizer) Progress(ctx context.Context, subject invidious.GrantSubject, op, videoID string, p invidiousaccount.Progress) (invidiousaccount.Progress, int) {
	result, err := a.credentials.Progress(ctx, subject.UserID, subject.Revision, subject.Digest, op, videoID, p)
	if errors.Is(err, identity.ErrConflict) {
		return result, 409
	}
	if errors.Is(err, identity.ErrInvalid) {
		return result, 400
	}
	return result, invidiousAuthStatus(err)
}

// Optional startup-only configuration for the Web account page.
type invidiousWebConfig struct {
	credentials *identity.InvidiousCredentials
	origin      string
	catalog     *musiccatalog.Provider
	youtube     *invidious.Adapter
}
