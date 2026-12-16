package identity

import (
	"context"
	"crypto/subtle"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"regexp"
	"strings"
)

// The cap fits Videre's ten-page pull (200 IDs per page) including a terminal
// page. History records are independent of credential rotation and revision.
const invidiousHistoryLimit = 1800
const invidiousHistoryBytes = 32768

var invidiousHistoryID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var invidiousHistoryLocalID = regexp.MustCompile(`^df[A-Za-z0-9_-]{8}B$`)

type invidiousHistoryRequest struct {
	id           string
	revision     int64
	digest       [32]byte
	op, videoID  string
	localEnabled bool
	view         string
	web          *subsonicAccess
	progress     *progressRequest
}

type invidiousHistoryStore interface {
	invidiousHistory(context.Context, invidiousHistoryRequest) ([]string, error)
}

// History accepts only the authenticated account identity. The store validates
// the credential, account revision and permissions again within its transaction.
func (s *InvidiousCredentials) History(ctx context.Context, id string, revision int64, digest [32]byte, op, videoID string, localEnabled bool) ([]string, error) {
	return s.HistoryForView(ctx, id, revision, digest, op, videoID, localEnabled, invidiousaccount.HistoryCombined)
}

func (s *InvidiousCredentials) HistoryForView(ctx context.Context, id string, revision int64, digest [32]byte, op, videoID string, localEnabled bool, view string) ([]string, error) {
	if !invidiousaccount.ValidHistoryView(view) {
		return nil, ErrInvalid
	}
	req := invidiousHistoryRequest{view: view, id: id, revision: revision, digest: digest, op: op, videoID: videoID, localEnabled: localEnabled}
	if !idPattern.MatchString(id) || revision < 1 || digest == ([32]byte{}) {
		return nil, ErrUnauthorized
	}
	switch op {
	case "list", "clear":
		if videoID != "" {
			return nil, ErrInvalid
		}
	case "add", "delete":
		if !invidiousHistoryID.MatchString(videoID) {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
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
	ids, err := store.invidiousHistory(ctx, req)
	if op != "list" {
		return nil, err
	}
	return ids, err
}
func (q invidiousHistoryRequest) access(u User, r invidiousRecord, mask LibraryPermissions) (bool, error) {
	if !r.valid() || !mask.Valid() {
		return false, ErrInvalid
	}
	if q.web != nil {
		// The storage transaction has already validated the Web session.
		if u.ID != q.id || u.Disabled || u.Revision != q.web.revision {
			return false, ErrUnauthorized
		}
		if !r.permitted(u, mask) {
			return false, ErrInvidiousDenied
		}
		return false, nil // Web YouTube is remote-only.
	}
	if u.ID != q.id || u.Disabled || u.Revision != q.revision || !r.configured(u) || subtle.ConstantTimeCompare(r.Digest, q.digest[:]) != 1 {
		return false, ErrUnauthorized
	}
	if !r.permitted(u, mask) {
		return false, ErrInvidiousDenied
	}
	local := q.localEnabled && (u.Role == RoleAdmin || mask.LocalMusic())
	if q.op == "add" && invidiousHistoryLocalID.MatchString(q.videoID) && !local {
		return false, ErrInvidiousDenied
	}
	// Deletion is safe even if permission has since changed: a user can remove
	// their own historical records without revealing whether the record existed.
	return local, nil
}
func decodeInvidiousHistory(raw []byte) ([]string, error) {
	ids := []string{}
	if len(raw) == 0 {
		return ids, nil
	}
	if len(raw) > invidiousHistoryBytes || json.Unmarshal(raw, &ids) != nil || ids == nil || len(ids) > invidiousHistoryLimit {
		return nil, ErrInvalid
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		plain, tagged := strings.CutPrefix(id, musicPrefix)
		if !invidiousHistoryID.MatchString(plain) || (tagged && invidiousHistoryLocalID.MatchString(plain)) || seen[id] {
			return nil, ErrInvalid
		}
		seen[id] = true
	}
	return ids, nil
}

// v14 keeps the existing newest-first array. Only remote music needs a
// prefix. Synthetic local IDs are always music. A recording played both ways
// has two independent slots; only the plain video slot owns resume progress.
const musicPrefix = "m:"

func historyEntry(entry string) (string, bool) {
	id, tagged := strings.CutPrefix(entry, musicPrefix)
	return id, tagged || invidiousHistoryLocalID.MatchString(id)
}

func (q invidiousHistoryRequest) apply(ids []string, local bool) ([]string, error) {
	out := make([]string, 0, min(len(ids)+1, invidiousHistoryLimit))
	switch q.op {
	case "list", "clear", "delete":
	case "add":
		entry := q.videoID
		if q.view == invidiousaccount.HistoryMusic && !invidiousHistoryLocalID.MatchString(entry) {
			entry = musicPrefix + entry
		}
		out = append(out, entry)
		for _, prev := range ids {
			if len(out) == invidiousHistoryLimit {
				break
			}
			if prev != entry {
				out = append(out, prev)
			}
		}
		return out, nil
	default:
		return nil, ErrInvalid
	}
	seen := make(map[string]bool, len(ids))
	for _, entry := range ids {
		id, music := historyEntry(entry)
		matches := q.view == "" || q.view == invidiousaccount.HistoryCombined || (q.view == invidiousaccount.HistoryMusic) == music
		if q.op == "list" {
			if matches && !seen[id] && (local || !invidiousHistoryLocalID.MatchString(id)) {
				out = append(out, id)
				seen[id] = true
			}
		} else if !matches || (q.op == "delete" && id != q.videoID) {
			out = append(out, entry)
		}
	}
	return out, nil
}
