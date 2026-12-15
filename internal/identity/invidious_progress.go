package identity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"

	"directfin/internal/invidiousaccount"
)

const progressBytes = 524288
const maxProgressMS = 7 * 24 * 60 * 60 * 1000

// Only one lease per video/account; a newer start invalidates the older player.
type progressRequest struct {
	input  invidiousaccount.Progress
	result invidiousaccount.Progress
}
type progressRecords map[string]invidiousaccount.Progress

func validProgressLease(s string) bool {
	if len(s) != 32 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func validProgress(p invidiousaccount.Progress) bool {
	return validProgressLease(p.Lease) && p.Sequence >= 0 && p.PositionMS >= 0 && p.PositionMS <= maxProgressMS && p.DurationMS >= 0 && p.DurationMS <= maxProgressMS && (p.DurationMS == 0 || p.PositionMS <= p.DurationMS)
}
func decodeProgress(raw []byte) (progressRecords, error) {
	m := progressRecords{}
	if len(raw) == 0 {
		return m, nil
	}
	if len(raw) > progressBytes || json.Unmarshal(raw, &m) != nil || m == nil || len(m) > invidiousHistoryLimit {
		return nil, ErrInvalid
	}
	for id, p := range m {
		if !invidiousHistoryID.MatchString(id) || invidiousHistoryLocalID.MatchString(id) || !validProgress(p) {
			return nil, ErrInvalid
		}
	}
	return m, nil
}
func pruneProgress(m progressRecords, ids []string) bool {
	keep := make(map[string]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	changed := false
	for id := range m {
		if !keep[id] {
			delete(m, id)
			changed = true
		}
	}
	return changed
}
func (s *InvidiousCredentials) Progress(ctx context.Context, id string, revision int64, digest [32]byte, op, videoID string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
	var zero invidiousaccount.Progress
	if !idPattern.MatchString(id) || revision < 1 || digest == ([32]byte{}) {
		return zero, ErrUnauthorized
	}
	p, err := prepareProgress(op, videoID, p)
	if err != nil {
		return zero, err
	}
	store, ok := s.store.(invidiousHistoryStore)
	if !ok {
		return zero, ErrInvalid
	}
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return zero, err
	}
	defer done()
	req := &progressRequest{input: p}
	_, err = store.invidiousHistory(ctx, invidiousHistoryRequest{id: id, revision: revision, digest: digest, op: op, videoID: videoID, progress: req})
	if err != nil {
		return zero, err
	}
	return req.result, nil
}

// Share validation and lease generation between API-key and browser callers.
func prepareProgress(op, videoID string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
	var zero invidiousaccount.Progress
	if !invidiousHistoryID.MatchString(videoID) || invidiousHistoryLocalID.MatchString(videoID) {
		return zero, ErrInvalid
	}
	switch op {
	case "progress-get":
		if p != zero {
			return zero, ErrInvalid
		}
	case "progress-start":
		if p != zero {
			return zero, ErrInvalid
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return zero, err
		}
		p.Lease = hex.EncodeToString(nonce[:])
	case "progress-put":
		if !validProgress(p) || p.Sequence < 1 {
			return zero, ErrInvalid
		}
	default:
		return zero, ErrInvalid
	}
	return p, nil
}

// WebProgress uses the same transaction, history and leases as native clients,
// with the existing browser session rechecked inside the storage transaction.
func (s *InvidiousCredentials) WebProgress(ctx context.Context, token, op, videoID string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
	var zero invidiousaccount.Progress
	p, err := prepareProgress(op, videoID, p)
	if err != nil {
		return zero, err
	}
	a, err := s.access(ctx, token)
	if err != nil {
		return zero, err
	}
	store, ok := s.store.(invidiousHistoryStore)
	if !ok {
		return zero, ErrInvalid
	}
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return zero, err
	}
	defer done()
	req := &progressRequest{input: p}
	_, err = store.invidiousHistory(ctx, invidiousHistoryRequest{id: a.userID, op: op, videoID: videoID, web: &a, progress: req})
	if err != nil {
		return zero, err
	}
	return req.result, nil
}

// Called under the same transaction as the history list and credential check.
// For legacy writes, prune progress on delete, clear and history-cap eviction.
func (q invidiousHistoryRequest) applyWithProgress(ids []string, local bool, m progressRecords) (out []string, changed bool, err error) {
	if q.progress == nil {
		out, err = q.apply(ids, local)
		if err != nil {
			return nil, false, err
		}
		if q.op != "list" {
			changed = pruneProgress(m, out)
		}
		return
	}
	p := q.progress
	old := m[q.videoID]
	present := false
	for _, id := range ids {
		if id == q.videoID {
			present = true
			break
		}
	}
	switch q.op {
	case "progress-get":
		if present {
			p.result = invidiousaccount.Progress{PositionMS: old.PositionMS, DurationMS: old.DurationMS}
		}
		return ids, false, nil
	case "progress-start":
		if !present {
			old = invidiousaccount.Progress{}
		}
		add := q
		add.op = "add"
		out, err = add.apply(ids, local)
		if err != nil {
			return nil, false, err
		}
		old.Lease = p.input.Lease
		old.Sequence = 0
		m[q.videoID] = old
		p.result = old
		pruneProgress(m, out)
		return out, true, nil
	case "progress-put":
		if !present || old.Lease == "" || old.Lease != p.input.Lease {
			return nil, false, ErrConflict
		}
		if old.Sequence == p.input.Sequence && old == p.input {
			return ids, false, nil
		}
		if p.input.Sequence <= old.Sequence {
			return nil, false, ErrConflict
		}
		m[q.videoID] = p.input
		return ids, true, nil
	default:
		return nil, false, ErrInvalid
	}
}
