package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const watchLaterRoot = "/api/v1/auth/watch_later"

// Shares the native API key + SID admission checks and transactional account
// permission checks. No normal playlist ID, title, or metadata is accepted.
func (a *Adapter) serveWatchLater(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values, b PlaylistBackend) {
	w.Header().Set("Cache-Control", "private, no-store")
	if len(q) != 0 || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		fail(w, 400, "invalid Watch Later request")
		return
	}
	c := invidiousaccount.PlaylistChange{WatchLater: true}
	if r.URL.Path == watchLaterRoot {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			fail(w, 405, "method not allowed")
			return
		}
		c.Op = "get"
	} else {
		id := strings.TrimPrefix(r.URL.Path, watchLaterRoot+"/")
		if !invidiousaccount.ValidVideoID(id) || invidiousaccount.LocalVideo(id) {
			fail(w, 400, "invalid video identifier")
			return
		}
		c.Updated = time.Now().Unix()
		switch r.Method {
		case http.MethodPut:
			c.Op = "add"
			entry, status := a.playlistEntry(r, subject, id)
			if status != 0 {
				playlistFailure(w, status)
				return
			}
			c.Entry = entry
		case http.MethodDelete:
			c.Op, c.VideoID = "remove", id
		default:
			w.Header().Set("Allow", "PUT, DELETE")
			fail(w, 405, "method not allowed")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, status := b.Playlists(ctx, subject, c, false)
	if status != 0 {
		playlistFailure(w, status)
		return
	}
	if c.Op != "get" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(rows) != 1 {
		fail(w, 503, "Watch Later unavailable")
		return
	}
	row := playlistRow(rows[0], 0)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"videos": row["videos"], "videoCount": row["videoCount"]})
}
