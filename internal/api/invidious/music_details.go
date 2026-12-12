package invidious

import (
	"context"
	"crypto/sha256"
	"directfin/internal/musiccatalog"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const catalogDetailTTL = 15 * time.Minute
const catalogDetailLimit = 32
const catalogArtLimit = 512

var catalogArtPath = regexp.MustCompile(`^/ggpht/dfcatalog_[a-f0-9]{64}$`)

type cachedAlbum struct {
	Album   discoveryAlbum
	Songs   []catalogSong
	Expires time.Time
}
type cachedArt struct {
	URL     string
	Expires time.Time
}
type detailCache struct {
	mu     sync.Mutex
	albums map[string]cachedAlbum
	art    map[string]cachedArt
}

func (c *musicCatalog) rememberAlbum(a discoveryAlbum, songs []catalogSong) {
	c.details.mu.Lock()
	defer c.details.mu.Unlock()
	if c.details.albums == nil {
		c.details.albums = make(map[string]cachedAlbum)
	}
	if _, ok := c.details.albums[a.PlaylistID]; !ok && len(c.details.albums) >= catalogDetailLimit {
		var oldest string
		var expiry time.Time
		for k, v := range c.details.albums {
			if oldest == "" || v.Expires.Before(expiry) {
				oldest, expiry = k, v.Expires
			}
		}
		delete(c.details.albums, oldest)
	}
	c.details.albums[a.PlaylistID] = cachedAlbum{a, songs, time.Now().Add(catalogDetailTTL)}
}
func (c *musicCatalog) forgetAlbum(id string) {
	c.details.mu.Lock()
	defer c.details.mu.Unlock()
	delete(c.details.albums, id)
}
func (c *musicCatalog) album(id string) (cachedAlbum, bool) {
	c.details.mu.Lock()
	defer c.details.mu.Unlock()
	v, ok := c.details.albums[id]
	if !ok || !v.Expires.After(time.Now()) {
		delete(c.details.albums, id)
		return cachedAlbum{}, false
	}
	return v, true
}

// Only the catalog can register artwork. Client-supplied URLs are never fetched.
func approvedCatalogArtwork(raw string) bool {
	return musiccatalog.ArtworkURL(raw) != nil
}
func (c *musicCatalog) artwork(raw string) string {
	if !approvedCatalogArtwork(raw) {
		return ""
	}
	digest := sha256.Sum256([]byte(raw))
	path := "/ggpht/dfcatalog_" + hex.EncodeToString(digest[:])
	c.details.mu.Lock()
	defer c.details.mu.Unlock()
	if c.details.art == nil {
		c.details.art = make(map[string]cachedArt)
	}
	if _, ok := c.details.art[path]; !ok && len(c.details.art) >= catalogArtLimit {
		var oldest string
		var expiry time.Time
		for k, v := range c.details.art {
			if oldest == "" || v.Expires.Before(expiry) {
				oldest, expiry = k, v.Expires
			}
		}
		delete(c.details.art, oldest)
	}
	c.details.art[path] = cachedArt{raw, time.Now().Add(catalogDetailTTL)}
	return path
}
func (c *musicCatalog) serveArtwork(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		fail(w, 400, "invalid artwork request")
		return
	}
	c.details.mu.Lock()
	v, ok := c.details.art[r.URL.Path]
	if !v.Expires.After(time.Now()) {
		delete(c.details.art, r.URL.Path)
		ok = false
	}
	c.details.mu.Unlock()
	if !ok {
		fail(w, 404, "catalog artwork unavailable")
		return
	}
	if body, typ, ok := c.shared.Artwork(v.URL, maxBody); ok {
		w.Header().Set("Content-Type", typ)
		_, _ = w.Write(body)
		return
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		fail(w, 503, "catalog busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, v.URL, nil)
	if e != nil {
		fail(w, 502, "catalog artwork unavailable")
		return
	}
	req.Header.Set("Accept", "image/jpeg, image/png, image/webp")
	res, e := c.client.Do(req)
	if e != nil {
		fail(w, 502, "catalog artwork unavailable")
		return
	}
	defer res.Body.Close()
	typ, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if e != nil || res.StatusCode != 200 || (typ != "image/jpeg" && typ != "image/png" && typ != "image/webp") {
		fail(w, 502, "invalid catalog artwork")
		return
	}
	body, e := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if e != nil || len(body) > maxBody || http.DetectContentType(body) != typ {
		fail(w, 502, "invalid catalog artwork")
		return
	}
	if res.Header.Get("Retry-After") == "" {
		c.shared.RememberArtwork(v.URL, typ, body)
	}
	w.Header().Set("Content-Type", typ)
	_, _ = w.Write(body)
}
func (c *musicCatalog) songRow(s catalogSong) map[string]any {
	row := s.row()
	if art := c.artwork(s.Artwork); art != "" {
		row["musicMetadata"].(map[string]any)["thumbnails"] = []any{map[string]any{"url": art, "width": 0, "height": 0}}
	}
	return row
}
func musicMode(r *http.Request) bool {
	v := r.Header.Values(CatalogHeader)
	return len(v) == 1 && v[0] == "music"
}
func detailTarget(r *http.Request) (kind, id string) {
	if !musicMode(r) {
		return "", ""
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		return "", ""
	}
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	if len(p) == 2 && p[0] == "playlists" && catalogPlaylistID.MatchString(p[1]) {
		for k, v := range q {
			if len(v) != 1 || (k != "page" && k != "fields") || (k == "page" && v[0] != "1" && v[0] != "") {
				return "", ""
			}
		}
		return "album", p[1]
	}
	if len(p) >= 2 && p[0] == "channels" && catalogArtistID.MatchString(p[1]) {
		if len(p) == 2 {
			for k, v := range q {
				if k != "fields" || len(v) != 1 {
					return "", ""
				}
			}
			return "artist", p[1]
		}
		if len(p) == 3 && p[2] == "releases" && len(q) == 0 {
			return "releases", p[1]
		}
	}
	return "", ""
}
func (c *musicCatalog) artistDetail(ctx context.Context, id string) (discoveryArtist, []discoveryAlbum, bool) {
	var p struct {
		Artist discoveryArtist  `json:"artist"`
		Albums []discoveryAlbum `json:"albums"`
	}
	body := c.fetch(ctx, "/v1/artist", url.Values{"id": {id}})
	if json.Unmarshal(body, &p) != nil || p.Artist.ID != id || !validCatalogText(p.Artist.Name) {
		return discoveryArtist{}, nil, false
	}
	return p.Artist, p.Albums, true
}
func (c *musicCatalog) artistRow(a discoveryArtist) map[string]any {
	row := map[string]any{"author": a.Name, "authorId": a.ID, "authorUrl": "/channel/" + a.ID, "authorThumbnails": []any{}, "subCount": 0, "autoGenerated": false, "description": "", "latestVideos": []any{}, "tabs": []any{"releases"}}
	if art := c.artwork(a.Artwork); art != "" {
		row["authorThumbnails"] = []any{map[string]any{"url": art, "width": 0, "height": 0}}
	}
	return row
}
func (c *musicCatalog) albumDetail(v cachedAlbum) map[string]any {
	a := v.Album
	rows := make([]any, 0, len(v.Songs))
	for _, s := range v.Songs {
		m := c.songRow(s)
		if art := c.artwork(a.Artwork); art != "" {
			m["musicMetadata"].(map[string]any)["thumbnails"] = []any{map[string]any{"url": art, "width": 0, "height": 0}}
		}
		m["index"] = len(rows)
		m["musicMetadata"].(map[string]any)["albumPlaylistId"] = a.PlaylistID
		rows = append(rows, m)
	}
	m := map[string]any{"type": "youtubePlayList", "playlistId": a.PlaylistID, "title": a.Title, "author": a.Artist, "videoCount": len(rows), "videos": rows}
	if catalogArtistID.MatchString(a.ArtistID) {
		m["authorId"] = a.ArtistID
		m["authordId"] = a.ArtistID
		m["authorUrl"] = "/channel/" + a.ArtistID
	}
	if art := c.artwork(a.Artwork); art != "" {
		m["playlistThumbnail"] = art
	}
	return m
}

// Canonical successes retain identity, visibility and track membership. Only
// missing music evidence/artwork is augmented. Recovery is for JSON not-found
// or extraction failures, never gateway HTML, redirects, auth or rate limits.
func (c *musicCatalog) detail(ctx context.Context, r *http.Request, canonical map[string]any) map[string]any {
	kind, id := detailTarget(r)
	if kind == "album" && canonical != nil && canonical["isListed"] == false {
		c.forgetAlbum(id)
	}
	if kind == "" || canonical != nil && canonical["isListed"] == false {
		return nil
	}
	switch kind {
	case "album":
		v, ok := c.album(id)
		if !ok {
			return nil
		}
		if canonical == nil {
			if len(v.Songs) == 0 {
				return nil
			}
			return c.albumDetail(v)
		}
		if canonical["playlistId"] != id {
			return nil
		}
		if art := c.artwork(v.Album.Artwork); art != "" {
			canonical["playlistThumbnail"] = art
			// Attach cover and catalog labels only to exact track IDs already
			// present in the canonical playlist. Never change membership/order.
			byID := map[string]catalogSong{}
			for _, song := range v.Songs {
				byID[song.ID] = song
			}
			if rows, ok := canonical["videos"].([]any); ok {
				for _, raw := range rows {
					m, ok := raw.(map[string]any)
					if !ok || m["isListed"] == false {
						continue
					}
					id, _ := m["videoId"].(string)
					song, ok := byID[id]
					if !ok {
						continue
					}
					if m["musicMetadata"] == nil {
						metadata := c.songRow(song)["musicMetadata"].(map[string]any)
						metadata["albumPlaylistId"] = v.Album.PlaylistID
						metadata["thumbnails"] = []any{map[string]any{"url": art, "width": 0, "height": 0}}
						m["musicMetadata"] = metadata
					}
				}
			}
		}
		return canonical
	case "artist":
		if canonical != nil && canonical["authorId"] != id {
			return nil
		}
		a, albums, ok := c.artistDetail(ctx, id)
		if !ok {
			return nil
		}
		row := c.artistRow(a)
		if canonical == nil {
			if len(albums) == 0 {
				return nil
			}
			return row
		}
		if art := c.artwork(a.Artwork); art != "" {
			canonical["authorThumbnails"] = row["authorThumbnails"]
		}
		if len(albums) > 0 {
			tabs, _ := canonical["tabs"].([]any)
			found := false
			for _, tab := range tabs {
				if tab == "releases" {
					found = true
				}
			}
			if !found {
				canonical["tabs"] = append(tabs, "releases")
			}
		}
		return canonical
	case "releases":
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_, albums, ok := c.artistDetail(ctx, id)
		if !ok {
			return nil
		}
		hits := c.resolveAlbums(ctx, albums)
		if len(hits) == 0 {
			return nil
		}
		if canonical == nil {
			return map[string]any{"playlists": hits}
		}
		rows, ok := canonical["playlists"].([]any)
		if !ok {
			return nil
		}
		c.discardRestrictedAlbums(rows)
		if merged := prioritizeDiscovery(rows, hits, "playlist", "playlistId"); merged != nil {
			canonical["playlists"] = merged
		}
		return canonical
	}
	return nil
}
