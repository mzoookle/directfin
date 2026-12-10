package web

import (
	"encoding/json"
	"net/http"
)

func (a *Adapter) musicLyrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	x := a.Store.Load()
	if x == nil || x.Music == nil {
		http.Error(w, "Music library not ready", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	json.NewEncoder(w).Encode(a.Remote.LyricsFor(r.Context(), r.URL.Query().Get("id"), x.Music))
}
