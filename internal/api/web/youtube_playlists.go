package web

import (
	"crypto/rand"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func youtubePlaylistsError(w http.ResponseWriter, err error) {
	status := 503
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		status = 401
	case errors.Is(err, identity.ErrInvidiousDenied):
		status = 403
	case errors.Is(err, identity.ErrInvalid):
		status = 400
	case errors.Is(err, identity.ErrNotFound):
		status = 404
	case errors.Is(err, identity.ErrConflict):
		status = 409
	case errors.Is(err, identity.ErrBusy):
		status = 429
		w.Header().Set("Retry-After", "2")
	}
	message := "Playlist operation unavailable"
	if status == 403 {
		message = "Playlist access denied. Playlists containing hidden local music cannot be deleted from YouTube Web."
	}
	http.Error(w, message, status)
}
func youtubePlaylistURL(id string) string {
	return youtubeRoot + "?" + url.Values{"playlist": {id}}.Encode()
}
func (b *multiuserBrowser) loadYoutubePlaylists(w http.ResponseWriter, r *http.Request, v *youtubeView, id string, p int) bool {
	c := invidiousaccount.PlaylistChange{Op: "list"}
	if id != "" {
		c.Op = "get"
		c.ID = id
	}
	rows, err := b.auth.YoutubePlaylists(r, c)
	if err != nil {
		youtubePlaylistsError(w, err)
		return false
	}
	if id == "" {
		v.Title = "YouTube Playlists"
		v.Playlists = rows
		if len(rows) == 0 {
			v.Notice = "No playlists yet. Create a private playlist to get started."
		}
		return true
	}
	if len(rows) != 1 {
		http.Error(w, "Playlist unavailable", 503)
		return false
	}
	row := rows[0]
	v.Title = row.Title
	start := min((p-1)*24, len(row.Entries))
	end := min(start+24, len(row.Entries))
	row.Entries = row.Entries[start:end]
	v.Playlist = &row
	link := func(n int) string { return youtubePlaylistURL(id) + "&page=" + strconv.Itoa(n) }
	if p > 1 {
		v.Prev = link(p - 1)
	}
	if end < len(rows[0].Entries) {
		v.Next = link(p + 1)
	}
	return true
}
func (b *multiuserBrowser) serveYoutubePlaylists(w http.ResponseWriter, r *http.Request) {
	if !b.youtube.WebPlaylistsEnabled() {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.URL.RawPath != "" || r.URL.RawQuery != "" || r.ContentLength > 2048 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	// Use the existing same-origin and double-submit CSRF validation.
	if !b.auth.YoutubeHistoryForm(w, r) {
		return
	}
	for _, vs := range r.PostForm {
		if len(vs) != 1 {
			http.Error(w, "Invalid parameters", 400)
			return
		}
	}
	op := r.PostForm.Get("op")
	fields := map[string][]string{"create": {"title"}, "rename": {"playlist", "title"}, "delete": {"playlist", "confirm"}, "add": {"playlist", "video"}, "remove": {"playlist", "entry"}}
	keys, ok := fields[op]
	if !ok || len(r.PostForm) != len(keys)+2 {
		http.Error(w, "Invalid playlist operation", 400)
		return
	}
	for _, key := range keys {
		if !r.PostForm.Has(key) {
			http.Error(w, "Invalid parameters", 400)
			return
		}
	}
	c := invidiousaccount.PlaylistChange{Op: op, ID: r.PostForm.Get("playlist")}
	if op != "create" && !invidiousaccount.ValidPlaylistID(c.ID) {
		http.Error(w, "Invalid playlist", 400)
		return
	}
	switch op {
	case "create":
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			http.Error(w, "Playlist unavailable", 503)
			return
		}
		c.ID = "IVPLdf" + hex.EncodeToString(id[:])
		c.Title = strings.TrimSpace(r.PostForm.Get("title"))
		c.Updated = time.Now().Unix()
	case "rename":
		c.Title = strings.TrimSpace(r.PostForm.Get("title"))
		c.Updated = time.Now().Unix()
	case "delete":
		if r.PostForm.Get("confirm") != "yes" {
			http.Error(w, "Confirm playlist deletion", 400)
			return
		}
	case "remove":
		c.EntryID = r.PostForm.Get("entry")
		c.Updated = time.Now().Unix()
	case "add":
		id := r.PostForm.Get("video")
		if !invidiousaccount.ValidVideoID(id) || invidiousaccount.LocalVideo(id) {
			http.Error(w, "Invalid video", 400)
			return
		}
		// Check ownership before remote fetch. The mutation rechecks ownership.
		if _, err := b.auth.YoutubePlaylists(r, invidiousaccount.PlaylistChange{Op: "get", ID: c.ID}); err != nil {
			youtubePlaylistsError(w, err)
			return
		}
		entry, status := b.youtube.WebPlaylistEntry(r, id)
		if status != 200 {
			http.Error(w, "Video unavailable for playlist", status)
			return
		}
		c.Entry = entry
		c.Updated = time.Now().Unix()
	}
	if !c.Valid() {
		http.Error(w, "Invalid playlist operation", 400)
		return
	}
	if _, err := b.auth.YoutubePlaylists(r, c); err != nil {
		youtubePlaylistsError(w, err)
		return
	}
	target := youtubePlaylistURL(c.ID)
	if op == "delete" {
		target = youtubeRoot + "?playlists=1"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
