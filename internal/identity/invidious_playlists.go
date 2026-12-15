package identity

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
)

type invidiousPlaylistRequest struct {
	invidiousHistoryRequest
	change invidiousaccount.PlaylistChange
}
type invidiousPlaylistStore interface {
	invidiousPlaylists(context.Context, invidiousPlaylistRequest) ([]invidiousaccount.Playlist, error)
}

func (s *InvidiousCredentials) Playlists(ctx context.Context, id string, revision int64, digest [32]byte, change invidiousaccount.PlaylistChange, localEnabled bool) ([]invidiousaccount.Playlist, error) {
	if !idPattern.MatchString(id) || revision < 1 || digest == ([32]byte{}) {
		return nil, ErrUnauthorized
	}
	if !change.Valid() {
		return nil, ErrInvalid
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
	return store.invidiousPlaylists(ctx, invidiousPlaylistRequest{invidiousHistoryRequest: invidiousHistoryRequest{id: id, revision: revision, digest: digest, localEnabled: localEnabled}, change: change})
}
func (q invidiousPlaylistRequest) access(u User, r invidiousRecord, mask LibraryPermissions) (bool, error) {
	local, err := q.invidiousHistoryRequest.access(u, r, mask)
	if err != nil {
		return false, err
	}
	if q.change.Op == "add" && invidiousaccount.LocalVideo(q.change.Entry.VideoID) && !local {
		return false, ErrInvidiousDenied
	}
	return local, nil
}
func decodeInvidiousPlaylists(raw []byte) ([]invidiousaccount.Playlist, error) {
	rows := []invidiousaccount.Playlist{}
	if len(raw) == 0 {
		return rows, nil
	}
	if len(raw) > invidiousaccount.PlaylistBytes || json.Unmarshal(raw, &rows) != nil || rows == nil || len(rows) > invidiousaccount.PlaylistLimit {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	for _, p := range rows {
		if !p.Valid() || seen[p.ID] {
			return nil, ErrInvalid
		}
		seen[p.ID] = true
	}
	return rows, nil
}
func (q invidiousPlaylistRequest) readOnly() bool {
	return q.change.Op == "list" || q.change.Op == "get"
}

// Return separate stored and visible views. Never persist the filtered view.
func (q invidiousPlaylistRequest) apply(rows []invidiousaccount.Playlist, local bool) (stored, visible []invidiousaccount.Playlist, err error) {
	if q.change.WatchLater {
		return applyWatchLater(rows, q.change)
	}
	c := q.change
	stored = rows
	visible = []invidiousaccount.Playlist{}
	index := -1
	for i, p := range rows {
		if p.ID == c.ID {
			index = i
			break
		}
	}
	switch c.Op {
	case "list":
	case "create":
		if index >= 0 || len(rows) >= invidiousaccount.PlaylistLimit {
			return nil, nil, ErrConflict
		}
		stored = append(rows, invidiousaccount.Playlist{ID: c.ID, Title: c.Title, Updated: c.Updated, Entries: []invidiousaccount.Entry{}})
		index = len(stored) - 1
	case "get", "delete", "add", "remove", "rename", "reorder":
		if index < 0 {
			return nil, nil, ErrNotFound
		}
		p := &stored[index]
		switch c.Op {
		case "delete":
			if q.web != nil || c.RemoteOnly {
				for _, e := range p.Entries {
					if invidiousaccount.LocalVideo(e.VideoID) {
						return nil, nil, ErrInvidiousDenied
					}
				}
			}
			stored = append(stored[:index], stored[index+1:]...)
			return stored, visible, nil
		case "rename":
			p.Title = c.Title
			p.Updated = max(p.Updated, c.Updated)
		case "reorder":
			// A permission-filtered view cannot reorder unseen entries. Remote-only
			// clients must not reorder a mixed playlist even with local access.
			if !local || c.RemoteOnly {
				for _, e := range p.Entries {
					if invidiousaccount.LocalVideo(e.VideoID) {
						return nil, nil, ErrInvidiousDenied
					}
				}
			}
			ordered, ok := c.Reordered(p.Entries)
			if !ok {
				return nil, nil, ErrConflict
			}
			p.Entries = ordered
			p.Updated = max(p.Updated, c.Updated)
		case "add":
			if !local && invidiousaccount.LocalVideo(c.Entry.VideoID) {
				return nil, nil, ErrInvidiousDenied
			}
			if len(p.Entries) >= invidiousaccount.PlaylistTrackLimit {
				return nil, nil, ErrConflict
			}
			for _, e := range p.Entries {
				if e.ID == c.Entry.ID {
					return nil, nil, ErrConflict
				}
			}
			p.Entries = append(p.Entries, c.Entry)
			p.Updated = max(p.Updated, c.Updated)
		case "remove":
			for i, e := range p.Entries {
				if e.ID == c.EntryID {
					if !local && invidiousaccount.LocalVideo(e.VideoID) {
						break
					}
					p.Entries = append(p.Entries[:i], p.Entries[i+1:]...)
					p.Updated = max(p.Updated, c.Updated)
					break
				}
			}
		}
	default:
		return nil, nil, ErrInvalid
	}
	if c.Op != "list" {
		if index < 0 {
			return nil, nil, ErrNotFound
		}
		rows = stored[index : index+1]
	} else {
		rows = stored
	}
	for _, p := range rows {
		entries := make([]invidiousaccount.Entry, 0, len(p.Entries))
		for _, e := range p.Entries {
			if local || !invidiousaccount.LocalVideo(e.VideoID) {
				entries = append(entries, e)
			}
		}
		p.Entries = entries
		visible = append(visible, p)
	}
	return stored, visible, nil
}
