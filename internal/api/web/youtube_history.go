package web

import (
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"encoding/json"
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
	case errors.Is(err, identity.ErrConflict):
		status = http.StatusConflict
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
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if !b.auth.YoutubeHistoryForm(w, r) {
		return
	}
	if len(r.PostForm["csrf"]) != 1 || len(r.PostForm["op"]) != 1 || len(r.PostForm["v"]) != 1 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	op, id := r.PostForm.Get("op"), r.PostForm.Get("v")
	if op == "progress-get" || op == "progress-start" || op == "progress-put" {
		b.serveYoutubeProgress(w, r, op, id)
		return
	}
	view := invidiousaccount.HistoryCombined
	fields := 3
	if op == "delete" && len(r.PostForm["view"]) == 1 {
		view = r.PostForm.Get("view")
		fields++
	}
	if !invidiousaccount.ValidHistoryView(view) || len(r.PostForm) != fields || (op != "add" && op != "delete") {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	if _, err := b.auth.YoutubeHistory(r, op, id, view); err != nil {
		youtubeHistoryError(w, err)
		return
	}
	if op == "delete" {
		http.Redirect(w, r, youtubeRoot+"?history="+view, http.StatusSeeOther)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (b *multiuserBrowser) loadYoutubeHistory(w http.ResponseWriter, r *http.Request, v *youtubeView, p int) bool {
	ids, err := b.auth.YoutubeHistory(r, "list", "", v.HistoryView)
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
		return youtubeRoot + "?" + url.Values{"history": {v.HistoryView}, "page": {strconv.Itoa(n)}}.Encode()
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

// Called only after the existing browser CSRF and session boundary.
func (b *multiuserBrowser) serveYoutubeProgress(w http.ResponseWriter, r *http.Request, op, id string) {
	p, err := parseYoutubeProgressForm(r.PostForm, op)
	if err != nil {
		youtubeHistoryError(w, err)
		return
	}
	result, err := b.auth.YoutubeProgress(r, op, id, p)
	if err != nil {
		youtubeHistoryError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if op == "progress-put" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func parseYoutubeProgressForm(form url.Values, op string) (invidiousaccount.Progress, error) {
	var p invidiousaccount.Progress
	if op == "progress-get" || op == "progress-start" {
		if len(form) != 3 {
			return p, identity.ErrInvalid
		}
		return p, nil
	}
	if op != "progress-put" || len(form) != 7 {
		return p, identity.ErrInvalid
	}
	for _, field := range []string{"positionMs", "durationMs", "lease", "sequence"} {
		if len(form[field]) != 1 {
			return p, identity.ErrInvalid
		}
	}
	var err error
	p.PositionMS, err = strconv.ParseInt(form.Get("positionMs"), 10, 64)
	if err != nil {
		return p, identity.ErrInvalid
	}
	p.DurationMS, err = strconv.ParseInt(form.Get("durationMs"), 10, 64)
	if err != nil {
		return p, identity.ErrInvalid
	}
	p.Sequence, err = strconv.ParseInt(form.Get("sequence"), 10, 64)
	if err != nil {
		return p, identity.ErrInvalid
	}
	p.Lease = form.Get("lease")
	return p, nil
}
