package server

import (
	"context"
	"directfin/internal/api/invidious"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"errors"
)

func (a invidiousAuthorizer) Subscriptions(ctx context.Context, subject invidious.GrantSubject, op string, row invidiousaccount.Subscription, localEnabled bool) ([]invidiousaccount.Subscription, int) {
	rows, err := a.credentials.Subscriptions(ctx, subject.UserID, subject.Revision, subject.Digest, op, row, localEnabled)
	if errors.Is(err, identity.ErrConflict) {
		return nil, 409
	}
	return rows, invidiousAuthStatus(err)
}
