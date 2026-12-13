package identity

import "context"

// WebHistory uses the same records as Videre without requiring an API key.
// Storage checks the exact session and current permissions in its transaction.
// Web never lists or mutates synthetic local music IDs, and cannot clear them.
func (s *InvidiousCredentials) WebHistory(ctx context.Context, token, op, videoID string) ([]string, error) {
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
	return store.invidiousHistory(ctx, invidiousHistoryRequest{id: a.userID, op: op, videoID: videoID, web: &a})
}
