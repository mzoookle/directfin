package web

import (
	"crypto/sha256"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
)

const castYouTubePrefix = castReceiverPrefix + "youtube/"

// The grant binds the exact encrypted stream token as well as the video ID.
// Replacing the token with another video, format or account cannot reuse it.
func youtubeCastResource(id, token string) (identity.CastResource, bool) {
	if !invidiousaccount.ValidVideoID(id) || invidiousaccount.LocalVideo(id) || len(token) == 0 || len(token) > 16000 {
		return identity.CastResource{}, false
	}
	for _, c := range token {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return identity.CastResource{}, false
		}
	}
	hash := sha256.Sum256([]byte(token))
	return identity.CastResource{Kind: identity.CastYouTubeVideo, Item: id, Source: hex.EncodeToString(hash[:])}, true
}

func (b *multiuserBrowser) serveYouTubeCastController(w http.ResponseWriter, r *http.Request) {
	if b.youtube == nil || b.castGrants == nil {
		http.NotFound(w, r)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	id := q.Get("youtube")
	if err != nil || r.URL.RawPath != "" || len(q) != 1 || len(q["youtube"]) != 1 || !invidiousaccount.ValidVideoID(id) || invidiousaccount.LocalVideo(id) {
		http.Error(w, "Invalid video request", 400)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if !b.youtubeRecheck(w, r) {
		return
	}
	principal, err := b.auth.ResolveRequest(r)
	if err != nil {
		castFailure(w, err)
		return
	}
	watch, status := b.youtube.WebPlayback(r.Context(), id, principal.ID)
	if !b.youtubeRecheck(w, r) {
		return
	}
	if status != 200 {
		http.Error(w, "Video unavailable for Cast", status)
		return
	}
	if watch.Token == "" {
		http.Error(w, "This video has no compatible progressive MP4 stream for Cast", 422)
		return
	}
	resource, ok := youtubeCastResource(id, watch.Token)
	if !ok {
		http.Error(w, "Cast unavailable", 503)
		return
	}
	grant, err := b.auth.IssueCastGrant(r, b.castGrants, resource)
	if err != nil {
		castFailure(w, err)
		return
	}
	// Use the configured receiver origin, never the request's Host header.
	media := b.castBase + castYouTubePrefix + id + "?" + url.Values{"grant": {grant}, "df": {watch.Token}}.Encode()
	w.Header().Set("Referrer-Policy", "no-referrer")
	(&Adapter{}).renderCast(w, r, castView{Base: b.castBase, URL: media, MIME: "video/mp4", Name: watch.Title})
}

// Receivers do not have a browser cookie. Both the session-bound Cast grant
// and its exact opaque media token are required, including on each range seek.
func (b *multiuserBrowser) serveYouTubeCastReceiver(w http.ResponseWriter, r *http.Request) {
	if b.youtube == nil || b.castGrants == nil {
		http.NotFound(w, r)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, castYouTubePrefix)
	if r.URL.RawPath != "" || !invidiousaccount.ValidVideoID(id) || invidiousaccount.LocalVideo(id) || len(r.URL.RawQuery) > 17000 {
		http.Error(w, "Invalid Cast resource", 400)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	resource, ok := youtubeCastResource(id, q.Get("df"))
	grant := q.Get("grant")
	if err != nil || !ok || len(q) != 2 || len(q["df"]) != 1 || len(q["grant"]) != 1 || grant == "" || len(grant) > 200 {
		http.Error(w, "Unauthorized", 401)
		return
	}
	mediaCORS(w)
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "Method not allowed", 405)
		return
	}
	principal, err := b.castGrants.Resolve(r.Context(), grant, resource)
	if err != nil {
		castFailure(w, err)
		return
	}
	clean := r.Clone(r.Context())
	clean.URL.RawQuery = url.Values{"df": {q.Get("df")}}.Encode()
	clean.Header = make(http.Header)
	for _, value := range r.Header.Values("Range") {
		clean.Header.Add("Range", value)
	}
	b.youtube.WebStream(w, clean, principal.ID, func() bool {
		// Authorization is checked again after the upstream response arrives.
		p, err := b.castGrants.Resolve(r.Context(), grant, resource)
		if err != nil {
			castFailure(w, err)
			return false
		}
		if p.ID != principal.ID {
			http.Error(w, "Unauthorized", 401)
			return false
		}
		return true
	})
}
