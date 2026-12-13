package web

import (
	"directfin/internal/api/invidious"
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const youtubeRoot = "/browse/youtube/"

// Reuse the standard browser view and template; only the result body differs.
type youtubeView struct {
	view
	Videos []invidious.WebVideo
}

// EnableYoutube is startup-only. Do not expose this capability outside the
// existing multiuser browser's authenticated routing boundary.
func EnableYoutube(h http.Handler, a *invidious.Adapter) error {
	b, ok := h.(*multiuserBrowser)
	if !ok || a == nil || b.youtube != nil {
		return errors.New("YouTube Web requires a multiuser browser and Invidious adapter")
	}
	b.youtube = a
	return nil
}

func (b *multiuserBrowser) serveYoutube(w http.ResponseWriter, r *http.Request, nav view) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.URL.RawPath != "" || len(r.URL.RawQuery) > 2048 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, youtubeRoot+"thumbnail/"); ok {
		if len(q) != 0 {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		body, typ, status := b.youtube.WebThumbnail(r.Context(), id)
		if status != 200 {
			http.Error(w, "Thumbnail unavailable", status)
			return
		}
		// Recheck after the potentially slow upstream fetch, before disclosure.
		if !b.youtubeRecheck(w, r) {
			return
		}
		w.Header().Set("Content-Type", typ)
		_, _ = w.Write(body)
		return
	}
	if r.URL.Path != youtubeRoot {
		http.NotFound(w, r)
		return
	}
	for k, v := range q {
		if (k != "q" && k != "page") || len(v) != 1 {
			http.Error(w, "Invalid parameters", 400)
			return
		}
	}
	term := strings.TrimSpace(q.Get("q"))
	p := 1
	if q.Has("page") {
		p, err = strconv.Atoi(q.Get("page"))
		if err != nil || p < 1 || p > 100 {
			http.Error(w, "Invalid page", 400)
			return
		}
	}
	v := youtubeView{view: nav}
	v.Search = term
	if term != "" {
		rows, status := b.youtube.WebSearch(r.Context(), term, p)
		if status != 200 {
			http.Error(w, "YouTube search unavailable", status)
			return
		}
		if !b.youtubeRecheck(w, r) {
			return
		}
		v.Videos = rows
		if len(rows) == 0 {
			v.Notice = "No videos found."
		}
		link := func(n int) string {
			return youtubeRoot + "?" + url.Values{"q": {term}, "page": {strconv.Itoa(n)}}.Encode()
		}
		if p > 1 {
			v.Prev = link(p - 1)
		}
		if p < 100 && len(rows) > 0 {
			v.Next = link(p + 1)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	_ = page.ExecuteTemplate(w, "page.html", v)
}

func (b *multiuserBrowser) youtubeRecheck(w http.ResponseWriter, r *http.Request) bool {
	allowed, err := b.auth.YoutubeAccess(r)
	if err != nil {
		status := 503
		if errors.Is(err, identity.ErrUnauthorized) {
			status = 401
		} else if errors.Is(err, identity.ErrBusy) {
			status = 429
			w.Header().Set("Retry-After", "2")
		}
		http.Error(w, "Authorization unavailable", status)
		return false
	}
	if !allowed {
		http.Error(w, "Forbidden", 403)
		return false
	}
	return true
}
