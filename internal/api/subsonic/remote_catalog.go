package subsonic

import (
	"context"
	"directfin/internal/musiccatalog"
	"log/slog"
	"net/url"
	"sync"
	"time"
)

const catalogCacheLimit = 256
const catalogCacheTTL = 15 * time.Minute

type catalogSong struct {
	ID       string `json:"videoId"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Duration int    `json:"durationSeconds"`
	ArtistID string `json:"artistId"`
	AlbumID  string `json:"albumId"`
	Number   int    `json:"trackNumber"`
	Artwork  string `json:"artworkUrl"`
}

func (s catalogSong) video() remoteVideo {
	return remoteVideo{Type: "video", ID: s.ID, Title: s.Title, Author: s.Artist, Album: s.Album, Duration: s.Duration, Catalog: true, ArtistID: s.ArtistID, AlbumID: s.AlbumID}
}
func (s catalogSong) valid() bool {
	return s.video().valid() && validCatalogText(s.Artist) && len(s.Album) <= 1000
}

type catalogEntry struct {
	song    catalogSong
	expires time.Time
}
type musicCatalog struct {
	origin     *url.URL
	mu         sync.Mutex
	cache      map[string]catalogEntry
	art        map[string]catalogArtRef
	images     map[string]catalogImage
	imageBytes int
}

func newMusicCatalog(raw string) *musicCatalog {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil
	}
	slog.Info("remote music catalog initialized", "provider", "ytmusicapi")
	return &musicCatalog{origin: u, cache: make(map[string]catalogEntry), art: make(map[string]catalogArtRef), images: make(map[string]catalogImage)}
}
func (c *musicCatalog) remember(s catalogSong) {
	if !s.valid() {
		return
	}
	// Do not retain arbitrary strings from optional metadata fields. The
	// upstream response cap alone does not bound the aggregate cache size.
	if !catalogArtistID.MatchString(s.ArtistID) {
		s.ArtistID = ""
	}
	if !catalogAlbumID.MatchString(s.AlbumID) {
		s.AlbumID = ""
	}
	if catalogArtworkURL(s.Artwork) == nil {
		s.Artwork = ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for id, e := range c.cache {
		if !e.expires.After(now) {
			delete(c.cache, id)
		}
	}
	if _, ok := c.cache[s.ID]; !ok && len(c.cache) >= catalogCacheLimit {
		var oldest string
		var expires time.Time
		for id, e := range c.cache {
			if oldest == "" || e.expires.Before(expires) {
				oldest, expires = id, e.expires
			}
		}
		delete(c.cache, oldest)
	}
	c.cache[s.ID] = catalogEntry{s, now.Add(catalogCacheTTL)}
	c.rememberArtLocked(remotePrefix+s.ID, s.Artwork, now)
}
func (c *musicCatalog) lookup(id string) (catalogSong, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.cache[id]
	if !ok || !e.expires.After(time.Now()) {
		delete(c.cache, id)
		return catalogSong{}, false
	}
	return e.song, true
}
func (p *RemoteMusic) catalogSearch(ctx context.Context, query string) []remoteVideo {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	u, err := musiccatalog.Endpoint(p.catalog.origin, "/v1/search", url.Values{"q": {query}, "limit": {"30"}})
	if err != nil {
		return nil
	}
	var response struct {
		Songs []catalogSong `json:"songs"`
	}
	if p.json(ctx, u, &response) != nil {
		return nil
	}
	results := make([]remoteVideo, 0, remoteResultLimit)
	seen := make(map[string]bool)
	for _, s := range response.Songs {
		v := s.video()
		if !s.valid() || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		p.catalog.remember(s)
		results = append(results, v)
		if len(results) >= remoteResultLimit {
			break
		}
	}
	return results
}
