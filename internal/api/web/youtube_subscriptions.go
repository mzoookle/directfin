package web

import (
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

func youtubeSubscriptionsError(w http.ResponseWriter, err error) {
	status := 503
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		status = 401
	case errors.Is(err, identity.ErrInvidiousDenied):
		status = 403
	case errors.Is(err, identity.ErrInvalid):
		status = 400
	case errors.Is(err, identity.ErrConflict):
		status = 409
	case errors.Is(err, identity.ErrBusy):
		status = 429
		w.Header().Set("Retry-After", "2")
	}
	http.Error(w, "Subscriptions unavailable", status)
}
func (b *multiuserBrowser) serveYoutubeSubscriptions(w http.ResponseWriter, r *http.Request) {
	if !b.youtube.WebSubscriptionsEnabled() {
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
	if !b.auth.YoutubeHistoryForm(w, r) {
		return
	}
	if len(r.PostForm) != 3 || len(r.PostForm["op"]) != 1 || len(r.PostForm["channel"]) != 1 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	op, id := r.PostForm.Get("op"), r.PostForm.Get("channel")
	if !invidiousaccount.ValidChannel(id) || invidiousaccount.LocalArtist(id) || (op != "add" && op != "delete") {
		http.Error(w, "Invalid channel or operation", 400)
		return
	}
	row := invidiousaccount.Subscription{AuthorID: id}
	if op == "add" {
		var status int
		row, status = b.youtube.WebSubscription(r, id)
		if status != 200 {
			http.Error(w, "Channel unavailable", status)
			return
		}
	}
	if _, err := b.auth.YoutubeSubscriptions(r, op, row); err != nil {
		youtubeSubscriptionsError(w, err)
		return
	}
	http.Redirect(w, r, youtubeRoot+"?subscriptions=1", http.StatusSeeOther)
}
func youtubePage(v *youtubeView, key string, p, total, size int) (int, int) {
	start := min((p-1)*size, total)
	end := min(start+size, total)
	link := func(n int) string {
		return youtubeRoot + "?" + url.Values{key: {"1"}, "page": {strconv.Itoa(n)}}.Encode()
	}
	if p > 1 {
		v.Prev = link(p - 1)
	}
	if end < total {
		v.Next = link(p + 1)
	}
	return start, end
}
func (b *multiuserBrowser) loadYoutubeSubscriptions(w http.ResponseWriter, r *http.Request, v *youtubeView, p int) bool {
	rows, err := b.auth.YoutubeSubscriptions(r, "list", invidiousaccount.Subscription{})
	if err != nil {
		youtubeSubscriptionsError(w, err)
		return false
	}
	start, end := youtubePage(v, "subscriptions", p, len(rows), 24)
	v.Subscriptions = rows[start:end]
	if len(rows) == 0 {
		v.Notice = "No subscriptions yet. Open a video to subscribe to its channel."
	}
	return true
}
func (b *multiuserBrowser) loadYoutubeLatest(w http.ResponseWriter, r *http.Request, v *youtubeView, p int) bool {
	subs, err := b.auth.YoutubeSubscriptions(r, "list", invidiousaccount.Subscription{})
	if err != nil {
		youtubeSubscriptionsError(w, err)
		return false
	}
	rows, partial, status := b.youtube.WebLatestUploads(r.Context(), subs)
	// Re-read subscriptions transactionally after upstream fetches, including failures.
	current, err := b.auth.YoutubeSubscriptions(r, "list", invidiousaccount.Subscription{})
	if err != nil {
		youtubeSubscriptionsError(w, err)
		return false
	}
	if status != 200 {
		v.Notice = "Latest uploads temporarily unavailable. Refresh to retry or use Search."
		return true
	}
	allowed := map[string]bool{}
	for _, sub := range current {
		allowed[sub.AuthorID] = true
	}
	for _, row := range rows {
		if allowed[row.ChannelID] {
			v.Videos = append(v.Videos, row.Video)
		}
	}
	start, end := youtubePage(v, "latest", p, len(v.Videos), 24)
	v.Videos = v.Videos[start:end]
	if partial {
		v.Notice = "Some channels are temporarily unavailable or still being refreshed. Refresh to retry."
	} else if len(current) == 0 {
		v.Notice = "Subscribe to channels to see their latest uploads here."
	} else if len(v.Videos) == 0 {
		v.Notice = "No uploads found on this page."
	}
	return true
}
