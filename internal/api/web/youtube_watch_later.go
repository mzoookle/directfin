package web

import (
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const watchLaterPageURL = youtubeRoot + "?watch_later=1"
const watchLaterPageSize = 24

func validWatchLaterPage(q url.Values) bool {
	if len(q["watch_later"]) != 1 || q.Get("watch_later") != "1" {
		return false
	}
	for k, v := range q {
		if (k != "watch_later" && k != "page") || len(v) != 1 {
			return false
		}
	}
	return true
}

func youtubeWatchLaterError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		status = http.StatusUnauthorized
	case errors.Is(err, identity.ErrInvidiousDenied):
		status = http.StatusForbidden
	case errors.Is(err, identity.ErrInvalid):
		status = http.StatusBadRequest
	case errors.Is(err, identity.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, identity.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, identity.ErrBusy):
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", "2")
	}
	http.Error(w, "Watch Later operation unavailable", status)
}

func (b *multiuserBrowser) loadYoutubeWatchLater(w http.ResponseWriter, r *http.Request, v *youtubeView, p int) bool {
	rows, err := b.auth.YoutubePlaylists(r, invidiousaccount.PlaylistChange{Op: "get", WatchLater: true})
	if err != nil {
		youtubeWatchLaterError(w, err)
		return false
	}
	if len(rows) != 1 {
		http.Error(w, "Watch Later unavailable", 503)
		return false
	}
	if !b.youtubeRecheck(w, r) {
		return false
	}
	entries := rows[0].Entries
	start := min((p-1)*watchLaterPageSize, len(entries))
	end := min(start+watchLaterPageSize, len(entries))
	v.Title, v.WatchLaterPage = "Watch Later", true
	v.WatchLaterEntries = entries[start:end]
	if len(v.WatchLaterEntries) == 0 {
		v.Notice = "No saved videos on this page."
	}
	link := func(n int) string { return watchLaterPageURL + "&page=" + strconv.Itoa(n) }
	if p > 1 {
		v.Prev = link(p - 1)
	}
	if end < len(entries) {
		v.Next = link(p + 1)
	}
	return true
}

func parseWatchLaterForm(form url.Values) (op, id, target string, ok bool) {
	if len(form) != 4 {
		return "", "", "", false
	}
	for _, key := range []string{"csrf", "op", "video", "return"} {
		if len(form[key]) != 1 {
			return "", "", "", false
		}
	}
	op, id = form.Get("op"), form.Get("video")
	if (op != "add" && op != "remove") || !invidiousaccount.ValidVideoID(id) || invidiousaccount.LocalVideo(id) {
		return "", "", "", false
	}
	switch form.Get("return") {
	case "watch":
		target = youtubeRoot + "?" + url.Values{"v": {id}}.Encode()
	case "list":
		if op != "remove" {
			return "", "", "", false
		}
		target = watchLaterPageURL
	default:
		return "", "", "", false
	}
	return op, id, target, true
}

// The existing browser router has authenticated the account and checked access.
// Every operation also passes the cookie/permission transaction in WebPlaylists.
func (b *multiuserBrowser) serveYoutubeWatchLater(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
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
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if !b.auth.YoutubeHistoryForm(w, r) {
		return
	}
	op, id, target, ok := parseWatchLaterForm(r.PostForm)
	if !ok {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	c := invidiousaccount.PlaylistChange{Op: op, WatchLater: true, Updated: time.Now().Unix()}
	if op == "add" {
		entry, status := b.youtube.WebPlaylistEntry(r, id)
		if status != 200 {
			http.Error(w, "Video unavailable for Watch Later", status)
			return
		}
		c.Entry = entry
	} else {
		c.VideoID = id
	}
	if !c.Valid() {
		http.Error(w, "Invalid Watch Later operation", 400)
		return
	}
	if _, err := b.auth.YoutubePlaylists(r, c); err != nil {
		youtubeWatchLaterError(w, err)
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
