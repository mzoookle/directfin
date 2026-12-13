package web

import (
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

func youtubeHistoryError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		status = http.StatusUnauthorized
	case errors.Is(err, identity.ErrInvidiousDenied):
		status = http.StatusForbidden
	case errors.Is(err, identity.ErrInvalid):
		status = http.StatusBadRequest
	case errors.Is(err, identity.ErrBusy):
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", "2")
	}
	http.Error(w, "History unavailable", status)
}

func (b *multiuserBrowser) serveYoutubeHistory(w http.ResponseWriter, r *http.Request) {
	if !b.youtube.WebHistoryEnabled() {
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
	if len(r.PostForm) != 3 || len(r.PostForm["op"]) != 1 || len(r.PostForm["v"]) != 1 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	op, id := r.PostForm.Get("op"), r.PostForm.Get("v")
	if op != "add" && op != "delete" {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	if _, err := b.auth.YoutubeHistory(r, op, id); err != nil {
		youtubeHistoryError(w, err)
		return
	}
	if op == "delete" {
		http.Redirect(w, r, youtubeRoot+"?history=1", http.StatusSeeOther)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (b *multiuserBrowser) loadYoutubeHistory(w http.ResponseWriter, r *http.Request, v *youtubeView, p int) bool {
	ids, err := b.auth.YoutubeHistory(r, "list", "")
	if err != nil {
		youtubeHistoryError(w, err)
		return false
	}
	const size = 12
	start := min((p-1)*size, len(ids))
	end := min(start+size, len(ids))
	v.Videos = b.youtube.WebHistoryVideos(r.Context(), ids[start:end])
	// The potentially slow metadata lookup must not disclose data after revocation.
	if !b.youtubeRecheck(w, r) {
		return false
	}
	link := func(n int) string {
		return youtubeRoot + "?" + url.Values{"history": {"1"}, "page": {strconv.Itoa(n)}}.Encode()
	}
	if p > 1 {
		v.Prev = link(p - 1)
	}
	if end < len(ids) {
		v.Next = link(p + 1)
	}
	if len(v.Videos) == 0 {
		v.Notice = "No videos in your history on this page."
	}
	return true
}
