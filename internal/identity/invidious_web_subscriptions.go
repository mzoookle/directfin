package identity

import (
	"context"
	"directfin/internal/invidiousaccount"
)

// WebSubscriptions uses the same account rows as the API, but authenticates the
// exact Web session inside the storage transaction. Local artists stay private.
func (s *InvidiousCredentials) WebSubscriptions(ctx context.Context, token, op string, row invidiousaccount.Subscription) ([]invidiousaccount.Subscription, error) {
	switch op {
	case "list":
		if row != (invidiousaccount.Subscription{}) {
			return nil, ErrInvalid
		}
	case "add":
		if !row.Valid() || invidiousaccount.LocalArtist(row.AuthorID) {
			return nil, ErrInvalid
		}
	case "delete":
		if !invidiousaccount.ValidChannel(row.AuthorID) || invidiousaccount.LocalArtist(row.AuthorID) || row.Author != "" {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
	}
	a, err := s.access(ctx, token)
	if err != nil {
		return nil, err
	}
	store, ok := s.store.(invidiousSubscriptionStore)
	if !ok {
		return nil, ErrInvalid
	}
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return store.invidiousSubscriptions(ctx, invidiousSubscriptionRequest{invidiousHistoryRequest: invidiousHistoryRequest{id: a.userID, op: op, web: &a}, row: row})
}
