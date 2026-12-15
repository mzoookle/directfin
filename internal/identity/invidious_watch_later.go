package identity

import "directfin/internal/invidiousaccount"

// applyWatchLater operates only on the separately stored account collection.
// A read or remove from an empty collection never creates a persistent record.
func applyWatchLater(rows []invidiousaccount.Playlist, c invidiousaccount.PlaylistChange) (stored, visible []invidiousaccount.Playlist, err error) {
	if !c.WatchLater || !c.Valid() || len(rows) > 1 {
		return nil, nil, ErrInvalid
	}
	p := invidiousaccount.Playlist{ID: invidiousaccount.WatchLaterID, Title: "Watch Later", Updated: 1, Entries: []invidiousaccount.Entry{}}
	if len(rows) == 1 {
		p = rows[0]
		if !p.Valid() || p.ID != invidiousaccount.WatchLaterID || p.Title != "Watch Later" {
			return nil, nil, ErrInvalid
		}
	}
	seen := make(map[string]bool, len(p.Entries))
	index := -1
	for i, e := range p.Entries {
		if invidiousaccount.LocalVideo(e.VideoID) || !e.Listed || seen[e.VideoID] {
			return nil, nil, ErrInvalid
		}
		seen[e.VideoID] = true
		if c.Op == "remove" && e.VideoID == c.VideoID {
			index = i
		}
	}
	switch c.Op {
	case "get":
		return rows, []invidiousaccount.Playlist{p}, nil
	case "add":
		if seen[c.Entry.VideoID] {
			return rows, []invidiousaccount.Playlist{p}, nil
		}
		if len(p.Entries) >= invidiousaccount.PlaylistTrackLimit {
			return nil, nil, ErrConflict
		}
		for _, e := range p.Entries {
			if e.ID == c.Entry.ID {
				return nil, nil, ErrConflict
			}
		}
		p.Entries = append([]invidiousaccount.Entry{c.Entry}, p.Entries...)
	case "remove":
		if index < 0 {
			return rows, []invidiousaccount.Playlist{p}, nil
		}
		entries := make([]invidiousaccount.Entry, 0, len(p.Entries)-1)
		entries = append(entries, p.Entries[:index]...)
		p.Entries = append(entries, p.Entries[index+1:]...)
	}
	p.Updated = max(p.Updated, c.Updated)
	visible = []invidiousaccount.Playlist{p}
	if len(p.Entries) == 0 {
		return nil, visible, nil
	}
	return visible, visible, nil
}
