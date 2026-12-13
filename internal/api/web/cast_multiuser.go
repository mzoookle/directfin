package web

import (
	"directfin/internal/api/subsonic"
	"directfin/internal/api/webauth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

const castReceiverPrefix = "/browse/cast-receiver/"

// Configure once, before serving. Receiver URLs use a configured origin, never
// Host or forwarded headers. Legacy shared credentials are not installed.
func NewMultiuserBrowserWithCast(store *library.Store, auth *webauth.Handler, music bool, remote *subsonic.RemoteMusic, grants *identity.CastGrants, base string) (http.Handler, error) {
	u, err := url.Parse(base)
	if grants == nil || err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.String() != base {
		return nil, errors.New("invalid Cast configuration")
	}
	h, err := NewMultiuserBrowserWithMusic(store, auth, music, remote)
	if err != nil {
		return nil, err
	}
	b := h.(*multiuserBrowser)
	b.castGrants, b.castBase = grants, base
	auth.EnableCastProfile(base)
	return b, nil
}

// Only exact resource paths may reach the receiver. The signature binds the
// kind as well as both IDs; changing any path component invalidates the grant.
func castReceiverResource(path string) (identity.CastResource, bool) {
	tail, ok := strings.CutPrefix(path, castReceiverPrefix)
	if !ok {
		return identity.CastResource{}, false
	}
	parts := strings.Split(tail, "/")
	if len(parts) < 2 || len(parts) > 3 || parts[1] == "" {
		return identity.CastResource{}, false
	}
	resource := identity.CastResource{Kind: identity.CastKind(parts[0]), Item: parts[1]}
	switch resource.Kind {
	case identity.CastMovie, identity.CastEpisode:
		if len(parts) != 3 || parts[2] == "" {
			return resource, false
		}
		resource.Source = parts[2]
	case identity.CastLocalAudio, identity.CastRemoteAudio, identity.CastLocalArtwork, identity.CastRemoteArtwork:
		if len(parts) != 2 {
			return resource, false
		}
	default:
		return resource, false
	}
	return resource, true
}

func castVideoFile(x *library.Index, resource identity.CastResource) string {
	if x == nil {
		return ""
	}
	i := x.Items[resource.Item]
	if i == nil || i.ID != resource.Item {
		return ""
	}
	if (resource.Kind == identity.CastMovie && i.Type != "Movie") || (resource.Kind == identity.CastEpisode && i.Type != "Episode") {
		return ""
	}
	if resource.Kind != identity.CastMovie && resource.Kind != identity.CastEpisode {
		return ""
	}
	for _, f := range i.Files {
		if library.ID(f) == resource.Source {
			return f
		}
	}
	return ""
}

func castFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, identity.ErrUnauthorized) {
		http.Error(w, "Unauthorized", 401)
	} else if errors.Is(err, identity.ErrBusy) {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Authorization temporarily unavailable", 429)
	} else {
		http.Error(w, "Authorization unavailable", 503)
	}
}

func (b *multiuserBrowser) castURL(r *http.Request, resource identity.CastResource) (string, error) {
	grant, err := b.auth.IssueCastGrant(r, b.castGrants, resource)
	if err != nil {
		return "", err
	}
	path := castReceiverPrefix + string(resource.Kind) + "/" + url.PathEscape(resource.Item)
	if resource.Source != "" {
		path += "/" + url.PathEscape(resource.Source)
	}
	return b.castBase + path + "?" + url.Values{"grant": {grant}}.Encode(), nil
}

// Called only after cookie authentication and filtering of the pinned index.
// No grants are generated on listing/search pages, only on the selected controller.
func (b *multiuserBrowser) serveCastController(w http.ResponseWriter, r *http.Request, x *library.Index, remote *subsonic.RemoteMusic, music bool) {
	q := r.URL.Query()
	if q.Has("youtube") {
		b.serveYouTubeCastController(w, r)
		return
	}
	for k, v := range q {
		if (k != "item" && k != "source" && k != "track") || len(v) != 1 || v[0] == "" {
			http.Error(w, "Invalid parameters", 400)
			return
		}
	}
	if x == nil {
		http.Error(w, "Library not ready", 503)
		return
	}
	v := castView{Base: b.castBase}
	var resource, art identity.CastResource
	if track := q.Get("track"); track != "" {
		if len(q) != 1 || !music || x.Music == nil {
			http.NotFound(w, r)
			return
		}
		if subsonic.IsRemoteTrack(track) {
			if remote == nil {
				http.NotFound(w, r)
				return
			}
			resource = identity.CastResource{Kind: identity.CastRemoteAudio, Item: track}
			// Issue before any upstream call; recheck the current session and policy.
			var err error
			v.URL, err = b.castURL(r, resource)
			if err != nil {
				castFailure(w, err)
				return
			}
			t, err := remote.ResolveTrack(r.Context(), track)
			if err != nil {
				http.Error(w, "Remote audio unavailable", 502)
				return
			}
			v.Name, v.Artist, v.Album, v.MIME, v.Audio = t.Title, t.Artist, t.Album, "audio/mp4", true
			art = identity.CastResource{Kind: identity.CastRemoteArtwork, Item: track}
		} else {
			t := x.Music.Tracks[track]
			if t == nil || t.ID != track {
				http.NotFound(w, r)
				return
			}
			resource = identity.CastResource{Kind: identity.CastLocalAudio, Item: track}
			v.Name, v.Artist, v.Album, v.AlbumArtist, v.Disc, v.Number, v.MIME, v.Audio = t.Title, t.Artist, t.Album, t.AlbumArtist, t.Disc, t.Number, streaming.MIME(t.Path), true
			if al := x.Music.Albums[t.AlbumID]; al != nil && (al.Cover != "" || al.PictureTrack != nil) {
				art = identity.CastResource{Kind: identity.CastLocalArtwork, Item: al.ID}
			}
		}
	} else {
		if len(q) != 2 || q.Get("item") == "" || q.Get("source") == "" {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		resource = identity.CastResource{Kind: identity.CastMovie, Item: q.Get("item"), Source: q.Get("source")}
		i := x.Items[resource.Item]
		if i != nil && i.Type == "Episode" {
			resource.Kind = identity.CastEpisode
		}
		f := castVideoFile(x, resource)
		if f == "" {
			http.NotFound(w, r)
			return
		}
		v.Name, v.MIME = i.Name, streaming.MIME(f)
	}
	var err error
	if v.URL == "" {
		v.URL, err = b.castURL(r, resource)
		if err != nil {
			castFailure(w, err)
			return
		}
	}
	if art.Kind != "" {
		v.Art, err = b.castURL(r, art)
		if err != nil {
			castFailure(w, err)
			return
		}
	}
	(&Adapter{}).renderCast(w, r, v)
}

func (b *multiuserBrowser) serveCastReceiver(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, castYouTubePrefix) {
		b.serveYouTubeCastReceiver(w, r)
		return
	}
	resource, ok := castReceiverResource(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != 1 || len(q["grant"]) != 1 || q.Get("grant") == "" || len(q.Get("grant")) > 200 {
		http.Error(w, "Unauthorized", 401)
		return
	}
	// CORS is confined to this capability endpoint, never ordinary cookie routes.
	mediaCORS(w)
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "Method not allowed", 405)
		return
	}
	principal, err := b.castGrants.Resolve(r.Context(), q.Get("grant"), resource)
	if err != nil {
		castFailure(w, err)
		return
	}
	mask, err := b.auth.LibraryAccess(r.Context(), principal)
	if err != nil || !mask.Valid() {
		if err == nil {
			err = identity.ErrInvalid
		}
		castFailure(w, err)
		return
	}
	store, remote, music := b.permissionView(mask)
	x := store.Load()
	if x == nil {
		http.Error(w, "Library not ready", 503)
		return
	}
	// Pass only playback headers to downstream helpers, not receiver-supplied
	// cookies, authorization, Origin, Referer, or the grant query itself.
	clean := r.Clone(r.Context())
	clean.URL.RawQuery = ""
	clean.Header = make(http.Header)
	for _, key := range []string{"Range", "If-Range", "If-Modified-Since", "If-None-Match", "If-Match", "If-Unmodified-Since"} {
		for _, value := range r.Header.Values(key) {
			clean.Header.Add(key, value)
		}
	}
	out := privateBrowserWriter{w}
	switch resource.Kind {
	case identity.CastMovie, identity.CastEpisode:
		if f := castVideoFile(x, resource); f != "" {
			streaming.Serve(out, clean, f)
			return
		}
	case identity.CastLocalAudio:
		if music && x.Music != nil && mask.LocalMusic() {
			if t := x.Music.Tracks[resource.Item]; t != nil && t.ID == resource.Item {
				streaming.Serve(out, clean, t.Path)
				return
			}
		}
	case identity.CastLocalArtwork:
		if music && x.Music != nil && mask.LocalMusic() {
			if al := x.Music.Albums[resource.Item]; al != nil && al.ID == resource.Item {
				if al.Cover != "" {
					streaming.Serve(out, clean, al.Cover)
					return
				}
				if al.PictureTrack != nil {
					streaming.ServePicture(out, clean, al.PictureTrack)
					return
				}
			}
		}
	case identity.CastRemoteAudio:
		if music && remote != nil && subsonic.IsRemoteTrack(resource.Item) {
			if err := remote.StreamTrack(out, clean, resource.Item); err != nil {
				http.Error(out, "Remote audio unavailable", 502)
			}
			return
		}
	case identity.CastRemoteArtwork:
		if music && remote != nil && subsonic.IsRemoteTrack(resource.Item) {
			if err := remote.CoverTrack(out, clean, resource.Item); err != nil {
				http.NotFound(out, clean)
			}
			return
		}
	}
	http.NotFound(w, r)
}
