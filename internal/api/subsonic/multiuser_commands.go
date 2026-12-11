package subsonic

import (
	"net/http"
	"net/url"
	"strings"
)

// Keep newly implemented legacy endpoints closed until explicitly reviewed.
// scrobble is intentionally a no-op; no shared history or user data is stored.
func readOnlyMusicCommand(cmd string) bool {
	switch cmd {
	case "getLyrics", "getLyricsBySongId", "getMusicFolders", "getArtists", "getIndexes",
		"getArtist", "getAlbum", "getSong", "getMusicDirectory", "getAlbumList", "getAlbumList2",
		"search2", "search3", "getGenres", "getRandomSongs", "getSongsByGenre", "getStarred", "getStarred2",
		"getPlaylists", "getNowPlaying", "getBookmarks", "getPlayQueue", "getArtistInfo", "getArtistInfo2",
		"getAlbumInfo", "getAlbumInfo2", "getSimilarSongs", "getSimilarSongs2", "getTopSongs",
		"getInternetRadioStations", "getScanStatus", "stream", "download", "getCoverArt", "scrobble":
		return true
	default:
		return false
	}
}

// Only command parameters and range/conditional headers reach media code.
// Never forward raw query strings, form bodies, cookies or authentication
// headers to optional upstream providers. Preserve client cancellation.
func musicDispatchRequest(r *http.Request, q url.Values) (*http.Request, url.Values) {
	params := make(url.Values, len(q))
	for k, v := range q {
		switch strings.ToLower(k) {
		case "u", "p", "t", "s", "apikey", "api_key", "token", "password", "authorization":
			continue
		}
		params[k] = append([]string(nil), v...)
	}
	clean := r.Clone(r.Context())
	clean.URL.RawQuery, clean.URL.ForceQuery = "", false
	clean.RequestURI = clean.URL.RequestURI()
	clean.Body, clean.GetBody, clean.ContentLength = http.NoBody, nil, 0
	clean.Form, clean.PostForm, clean.MultipartForm = params, nil, nil
	clean.Header = make(http.Header)
	clean.Trailer = nil
	for _, k := range []string{"Range", "If-Range", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since"} {
		for _, v := range r.Header.Values(k) {
			clean.Header.Add(k, v)
		}
	}
	return clean, params
}

// The legacy artwork dispatcher may set a private max-age. Multiuser media
// must not be served from a browser/proxy cache after credential revocation.
// Intercept both explicit and implicit commits; leave legacy callers unchanged.
type privateMusicWriter struct{ http.ResponseWriter }

func (w privateMusicWriter) WriteHeader(code int) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.ResponseWriter.WriteHeader(code)
}
func (w privateMusicWriter) Write(p []byte) (int, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	return w.ResponseWriter.Write(p)
}
func (w privateMusicWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
