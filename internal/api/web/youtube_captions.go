package web

import (
	"encoding/json"
	"net/http"
	"net/url"
)

func (b *multiuserBrowser) serveYoutubeCaptions(w http.ResponseWriter, r *http.Request, q url.Values) {
	if len(q["v"]) != 1 || q.Get("v") == "" || (len(q) != 1 && !(len(q) == 2 && len(q["label"]) == 1 && q.Get("label") != "")) {
		http.Error(w, "Invalid caption request", 400)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if q.Has("label") {
		body, status := b.youtube.WebCaptionVTT(r.Context(), q.Get("v"), q.Get("label"))
		if !b.youtubeRecheck(w, r) {
			return
		}
		if status != 200 {
			http.Error(w, "Caption unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		_, _ = w.Write(body)
		return
	}
	rows, status := b.youtube.WebCaptions(r.Context(), q.Get("v"))
	if !b.youtubeRecheck(w, r) {
		return
	}
	if status != 200 {
		http.Error(w, "Captions unavailable", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rows)
}
