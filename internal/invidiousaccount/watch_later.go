package invidiousaccount

// Watch Later is stored separately from ordinary playlists. Its internal ID is
// never used for routing and does not reserve an ID in the playlist namespace.
const WatchLaterID = "IVPLdf00000000000000000000000000000000"

func (c PlaylistChange) validWatchLater() bool {
	if c.ID != "" || c.Title != "" || c.EntryID != "" || c.RemoteOnly || c.ExpectedOrder != nil || c.Order != nil {
		return false
	}
	switch c.Op {
	case "get":
		return c.Entry == (Entry{}) && c.VideoID == "" && c.Updated == 0
	case "add":
		return c.VideoID == "" && c.Updated > 0 && c.Entry.Valid() && c.Entry.Listed && !LocalVideo(c.Entry.VideoID)
	case "remove":
		return c.Entry == (Entry{}) && ValidVideoID(c.VideoID) && !LocalVideo(c.VideoID) && c.Updated > 0
	default:
		return false
	}
}
