package invidiousaccount

import (
	"regexp"
)

const PlaylistLimit = 32
const PlaylistTrackLimit = 500
const PlaylistPageSize = 100
const PlaylistBytes = 4 << 20

var playlistID = regexp.MustCompile(`^IVPLdf[a-f0-9]{32}$`)
var entryID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var localVideoID = regexp.MustCompile(`^df[A-Za-z0-9_-]{8}B$`)

func ValidPlaylistID(s string) bool { return playlistID.MatchString(s) }
func ValidEntryID(s string) bool    { return entryID.MatchString(s) }
func ValidVideoID(s string) bool    { return videoID.MatchString(s) }
func LocalVideo(s string) bool      { return localVideoID.MatchString(s) }

// Entry stores only a bounded metadata snapshot, never a URL or credential.
// Each occurrence has its own stable ID; repeated songs are allowed.
type Entry struct {
	ID       string `json:"indexId"`
	VideoID  string `json:"videoId"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	AuthorID string `json:"authorId,omitempty"`
	Duration int    `json:"lengthSeconds"`
	Listed   bool   `json:"isListed"`
}

func (e Entry) Valid() bool {
	return ValidEntryID(e.ID) && ValidVideoID(e.VideoID) && ValidName(e.Title) && (e.Author == "" || ValidName(e.Author)) && (e.AuthorID == "" || (ValidChannel(e.AuthorID) && LocalArtist(e.AuthorID) == LocalVideo(e.VideoID))) && e.Duration >= 0 && e.Duration <= 7*86400 && (!LocalVideo(e.VideoID) || !e.Listed)
}

type Playlist struct {
	ID      string  `json:"playlistId"`
	Title   string  `json:"title"`
	Updated int64   `json:"updated"`
	Entries []Entry `json:"entries"`
}

func (p Playlist) Valid() bool {
	if !ValidPlaylistID(p.ID) || !ValidName(p.Title) || p.Updated <= 0 || p.Entries == nil || len(p.Entries) > PlaylistTrackLimit {
		return false
	}
	seen := map[string]bool{}
	for _, e := range p.Entries {
		if !e.Valid() || seen[e.ID] {
			return false
		}
		seen[e.ID] = true
	}
	return true
}

type PlaylistChange struct {
	Op, ID, Title, EntryID string
	Entry                  Entry
	Updated                int64
	ExpectedOrder, Order   []string
	RemoteOnly             bool // Require an entirely remote playlist for destructive operations.
	WatchLater             bool // Select the separate Watch Later collection.
	VideoID                string // Only used to remove from Watch Later by video ID.
}

func (c PlaylistChange) Valid() bool {
	if c.WatchLater {
		return c.validWatchLater()
	}
	if c.VideoID != "" {
		return false
	}
	empty := c.Entry == (Entry{})
	if c.RemoteOnly && c.Op != "delete" && c.Op != "reorder" {
		return false
	}
	if c.Op != "reorder" && (c.ExpectedOrder != nil || c.Order != nil) {
		return false
	}
	switch c.Op {
	case "list":
		return c.ID == "" && c.Title == "" && c.EntryID == "" && empty && c.Updated == 0
	case "get", "delete":
		return ValidPlaylistID(c.ID) && c.Title == "" && c.EntryID == "" && empty && c.Updated == 0
	case "create":
		return ValidPlaylistID(c.ID) && ValidName(c.Title) && c.EntryID == "" && empty && c.Updated > 0
	case "rename":
		return ValidPlaylistID(c.ID) && ValidName(c.Title) && c.EntryID == "" && empty && c.Updated > 0
	case "reorder":
		return ValidPlaylistID(c.ID) && c.Title == "" && c.EntryID == "" && empty && c.Updated > 0 && validOrder(c.ExpectedOrder, c.Order)
	case "add":
		return ValidPlaylistID(c.ID) && c.Title == "" && c.EntryID == "" && c.Entry.Valid() && c.Updated > 0
	case "remove":
		return ValidPlaylistID(c.ID) && c.Title == "" && ValidEntryID(c.EntryID) && empty && c.Updated > 0
	}
	return false
}

// validOrder requires a complete permutation of the caller's observed entries.
// Non-nil empty arrays are allowed for an empty playlist.
func validOrder(expected, order []string) bool {
	if expected == nil || order == nil || len(expected) != len(order) || len(order) > PlaylistTrackLimit {
		return false
	}
	ids := make(map[string]bool, len(expected))
	for _, id := range expected {
		if !ValidEntryID(id) || ids[id] {
			return false
		}
		ids[id] = true
	}
	for _, id := range order {
		if !ids[id] {
			return false
		}
		delete(ids, id)
	}
	return len(ids) == 0
}

// Reordered checks the observed order against the current transaction's rows.
// A stale or incomplete request cannot silently overwrite concurrent changes.
func (c PlaylistChange) Reordered(entries []Entry) ([]Entry, bool) {
	if c.Op != "reorder" || !c.Valid() || len(entries) != len(c.ExpectedOrder) {
		return nil, false
	}
	byID := make(map[string]Entry, len(entries))
	for i, e := range entries {
		if e.ID != c.ExpectedOrder[i] {
			return nil, false
		}
		byID[e.ID] = e
	}
	out := make([]Entry, 0, len(entries))
	for _, id := range c.Order {
		out = append(out, byID[id])
	}
	return out, true
}
