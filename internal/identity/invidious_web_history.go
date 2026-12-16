package identity

import (
	"context"
	"directfin/internal/invidiousaccount"
)

// WebHistory uses the same records as Videre without requiring an API key.
// Storage checks the exact session and current permissions in its transaction.
// Web never lists or mutates synthetic local music IDs, and cannot clear them.
func (s *InvidiousCredentials) WebHistory(ctx context.Context, token, op, videoID string) ([]string, error) {
	return s.WebHistoryForView(ctx, token, op, videoID, invidiousaccount.HistoryCombined)
}

func (s *InvidiousCredentials) WebHistoryForView(ctx context.Context, token, op, videoID, view string) ([]string, error) {
	if !invidiousaccount.ValidHistoryView(view) || (op == "add" && view == invidiousaccount.HistoryMusic) {
		return nil, ErrInvalid
	}
	switch op {
	case "list":
		if videoID != "" {
			return nil, ErrInvalid
		}
	case "add", "delete":
		if !invidiousHistoryID.MatchString(videoID) || invidiousHistoryLocalID.MatchString(videoID) {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
	}
	a, err := s.access(ctx, token)
	if err != nil {
		return nil, err
	}
	store, ok := s.store.(invidiousHistoryStore)
	if !ok {
		return nil, ErrInvalid
	}
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	ids, err := store.invidiousHistory(ctx, invidiousHistoryRequest{view: view, id: a.userID, op: op, videoID: videoID, web: &a})
	if op != "list" {
		return nil, err
	}
	return ids, err
}
