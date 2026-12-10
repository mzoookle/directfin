package subsonic

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const catalogArtRefLimit = 1024
const catalogImageLimit = 64
const catalogImageBudget = 8 << 20
const catalogImageTTL = 5 * time.Minute

type catalogArtRef struct {
	raw     string
	expires time.Time
}
type catalogImage struct {
	data    []byte
	mime    string
	expires time.Time
}

// An external catalog is not authorized to turn Directfin into a generic proxy.
// Require an exact known image CDN hostname, HTTPS, default port and no redirects.
func catalogArtworkURL(raw string) *url.URL {
	if len(raw) == 0 || len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n\t ") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Path == "" || (u.Port() != "" && u.Port() != "443") {
		return nil
	}
	switch strings.ToLower(u.Hostname()) {
	case "lh3.googleusercontent.com", "lh4.googleusercontent.com", "lh5.googleusercontent.com", "lh6.googleusercontent.com", "yt3.ggpht.com", "yt3.googleusercontent.com":
	default:
		return nil
	}
	return u
}
func (a CatalogArtist) HasArtwork() bool { return catalogArtworkURL(a.Artwork) != nil }
func (a CatalogAlbum) HasArtwork() bool  { return catalogArtworkURL(a.Artwork) != nil }

func (c *musicCatalog) rememberArtLocked(id, raw string, now time.Time) {
	if catalogArtworkURL(raw) == nil {
		raw = ""
	}
	if old, ok := c.art[id]; ok && old.expires.After(now) && raw == "" && old.raw != "" {
		return
	}
	for k, v := range c.art {
		if !v.expires.After(now) {
			delete(c.art, k)
		}
	}
	if _, ok := c.art[id]; !ok && len(c.art) >= catalogArtRefLimit {
		var oldest string
		var expiry time.Time
		for k, v := range c.art {
			if oldest == "" || v.expires.Before(expiry) {
				oldest, expiry = k, v.expires
			}
		}
		delete(c.art, oldest)
	}
	c.art[id] = catalogArtRef{raw, now.Add(catalogCacheTTL)}
}
func (p *RemoteMusic) rememberDiscoveryArt(ar []CatalogArtist, al []CatalogAlbum) {
	if !p.HasCatalog() {
		return
	}
	c := p.catalog
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for _, a := range ar {
		c.rememberArtLocked(a.Key(), a.Artwork, now)
	}
	for _, a := range al {
		c.rememberArtLocked(a.Key(), a.Artwork, now)
	}
}
func (c *musicCatalog) artRef(id string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.art[id]
	if !ok || !v.expires.After(time.Now()) {
		delete(c.art, id)
		return "", false
	}
	return v.raw, true
}
func (c *musicCatalog) image(raw string) (catalogImage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.images[raw]
	if ok && !v.expires.After(time.Now()) {
		delete(c.images, raw)
		c.imageBytes -= len(v.data)
		return catalogImage{}, false
	}
	return v, ok
}
func (c *musicCatalog) rememberImage(raw string, v catalogImage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.images[raw]; ok {
		c.imageBytes -= len(old.data)
		delete(c.images, raw)
	}
	now := time.Now()
	for k, old := range c.images {
		if !old.expires.After(now) {
			c.imageBytes -= len(old.data)
			delete(c.images, k)
		}
	}
	for len(c.images) >= catalogImageLimit || c.imageBytes+len(v.data) > catalogImageBudget {
		var oldest string
		var expiry time.Time
		for k, old := range c.images {
			if oldest == "" || old.expires.Before(expiry) {
				oldest, expiry = k, old.expires
			}
		}
		if oldest == "" {
			return
		}
		c.imageBytes -= len(c.images[oldest].data)
		delete(c.images, oldest)
	}
	c.images[raw] = v
	c.imageBytes += len(v.data)
}
func (p *RemoteMusic) serveCatalogArtwork(w http.ResponseWriter, r *http.Request, id string) error {
	if !p.HasCatalog() {
		return errors.New("catalog unavailable")
	}
	c := p.catalog
	raw, known := c.artRef(id)
	if !known {
		// Stable entity artwork IDs continue to resolve after a restart. No arbitrary
		// URL is accepted from a caller; only the configured catalog returns one.
		switch {
		case IsCatalogArtist(id):
			_, _, _ = p.BrowseArtist(r.Context(), id)
		case IsCatalogAlbum(id):
			_, _, _ = p.BrowseAlbum(r.Context(), id, nil)
		}
		raw, _ = c.artRef(id)
	}
	u := catalogArtworkURL(raw)
	if u == nil {
		return errors.New("catalog artwork unavailable")
	}
	img, ok := c.image(raw)
	if !ok {
		if !p.acquire(r.Context()) {
			return errors.New("remote provider busy")
		}
		defer p.release()
		resp, err := p.request(r.Context(), p.metadata, http.MethodGet, u, "image/jpeg,image/png,image/webp", "")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return errors.New("catalog artwork unavailable")
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, remoteArtLimit+1))
		if err != nil || len(data) > remoteArtLimit {
			return errors.New("invalid artwork size")
		}
		mt := http.DetectContentType(data)
		header, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if (mt != "image/jpeg" && mt != "image/png" && mt != "image/webp") || mt != header {
			return errors.New("invalid artwork type")
		}
		img = catalogImage{data, mt, time.Now().Add(catalogImageTTL)}
		c.rememberImage(raw, img)
	}
	w.Header().Set("Content-Type", img.mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(img.data)))
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodHead {
		_, _ = w.Write(img.data)
	}
	return nil
}

// CoverEntity is called only after the existing Web or Subsonic authentication.
func (p *RemoteMusic) CoverEntity(w http.ResponseWriter, r *http.Request, id string) error {
	if !IsCatalogArtist(id) && !IsCatalogAlbum(id) {
		return errors.New("invalid catalog artwork id")
	}
	return p.serveCatalogArtwork(w, r, id)
}
