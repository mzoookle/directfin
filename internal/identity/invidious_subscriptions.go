package identity

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
)

type invidiousSubscriptionRequest struct {
	invidiousHistoryRequest
	row invidiousaccount.Subscription
}
type invidiousSubscriptionStore interface {
	invidiousSubscriptions(context.Context, invidiousSubscriptionRequest) ([]invidiousaccount.Subscription, error)
}

func (s *InvidiousCredentials) Subscriptions(ctx context.Context, id string, revision int64, digest [32]byte, op string, row invidiousaccount.Subscription, localEnabled bool) ([]invidiousaccount.Subscription, error) {
	if !idPattern.MatchString(id) || revision < 1 || digest == ([32]byte{}) {
		return nil, ErrUnauthorized
	}
	switch op {
	case "list":
		if row != (invidiousaccount.Subscription{}) {
			return nil, ErrInvalid
		}
	case "add":
		if !row.Valid() {
			return nil, ErrInvalid
		}
	case "delete":
		if !invidiousaccount.ValidChannel(row.AuthorID) || row.Author != "" {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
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
	return store.invidiousSubscriptions(ctx, invidiousSubscriptionRequest{invidiousHistoryRequest: invidiousHistoryRequest{id: id, revision: revision, digest: digest, op: op, localEnabled: localEnabled}, row: row})
}
func (q invidiousSubscriptionRequest) access(u User, r invidiousRecord, mask LibraryPermissions) (bool, error) {
	local, err := q.invidiousHistoryRequest.access(u, r, mask)
	if err != nil {
		return false, err
	}
	if q.op == "add" && invidiousaccount.LocalArtist(q.row.AuthorID) && !local {
		return false, ErrInvidiousDenied
	}
	return local, nil
}
func decodeInvidiousSubscriptions(raw []byte) ([]invidiousaccount.Subscription, error) {
	rows := []invidiousaccount.Subscription{}
	if len(raw) == 0 {
		return rows, nil
	}
	if len(raw) > invidiousaccount.SubscriptionBytes || json.Unmarshal(raw, &rows) != nil || rows == nil || len(rows) > invidiousaccount.SubscriptionLimit {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if !row.Valid() || seen[row.AuthorID] {
			return nil, ErrInvalid
		}
		seen[row.AuthorID] = true
	}
	return rows, nil
}
func (q invidiousSubscriptionRequest) apply(rows []invidiousaccount.Subscription, local bool) ([]invidiousaccount.Subscription, error) {
	out := make([]invidiousaccount.Subscription, 0, len(rows)+1)
	switch q.op {
	case "list":
		for _, row := range rows {
			if local || !invidiousaccount.LocalArtist(row.AuthorID) {
				out = append(out, row)
			}
		}
	case "add", "delete":
		found := false
		for _, row := range rows {
			if row.AuthorID == q.row.AuthorID {
				found = true
				if q.op == "add" {
					out = append(out, q.row)
				}
				continue
			}
			out = append(out, row)
		}
		if q.op == "add" && !found {
			if len(out) >= invidiousaccount.SubscriptionLimit {
				return nil, ErrConflict
			}
			out = append(out, q.row)
		}
	default:
		return nil, ErrInvalid
	}
	return out, nil
}
