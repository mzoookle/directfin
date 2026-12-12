package musiccatalog

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

// Provider is the process-scoped cache of public catalog details and validated
// artwork bytes. It does not authorize requests or hold client credentials.
// Callers retain their own transport, admission, references and playback grants.
type Provider struct {
	mu              sync.Mutex
	details, images responseCache
}

type entry struct {
	data    []byte
	mime    string
	expires time.Time
}
type responseCache struct {
	entries map[string]entry
	bytes   int
}

const (
	detailBudget = 4 << 20
	imageBudget  = 8 << 20
	entryLimit   = 64
	detailTTL    = 30 * time.Second
	imageTTL     = 5 * time.Minute
)

func NewProvider() *Provider { return &Provider{} }
func (c *responseCache) remove(k string) {
	if v, ok := c.entries[k]; ok {
		c.bytes -= len(v.data)
		delete(c.entries, k)
	}
}
func (c *responseCache) get(k string, limit int, now time.Time) (entry, bool) {
	v, ok := c.entries[k]
	if !ok {
		return entry{}, false
	}
	if !v.expires.After(now) {
		c.remove(k)
		return entry{}, false
	}
	if len(v.data) > limit {
		return entry{}, false
	}
	v.data = bytes.Clone(v.data)
	return v, true
}
func (c *responseCache) put(k string, v entry, budget int, now time.Time) {
	if len(v.data) > budget || len(v.data) == 0 {
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]entry)
	}
	for key, old := range c.entries {
		if !old.expires.After(now) {
			c.remove(key)
		}
	}
	c.remove(k)
	for len(c.entries) >= entryLimit || c.bytes+len(v.data) > budget {
		var oldest string
		var expiry time.Time
		for key, old := range c.entries {
			if oldest == "" || old.expires.Before(expiry) {
				oldest, expiry = key, old.expires
			}
		}
		c.remove(oldest)
	}
	v.data = bytes.Clone(v.data)
	c.entries[k] = v
	c.bytes += len(v.data)
}

var artistID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
var albumID = regexp.MustCompile(`^MPREb_[A-Za-z0-9_-]{1,100}$`)

// Cache only exact artist/album detail requests, never search, radio or lyrics.
// Full configured origin is part of the key. Validate the entity ID again on
// insertion; each adapter still validates its own decoded payload on use.
func detailKey(u *url.URL) (string, string, string) {
	if u == nil || len(u.String()) > 2048 {
		return "", "", ""
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil || len(q) != 1 || len(q["id"]) != 1 {
		return "", "", ""
	}
	id := q.Get("id")
	kind := ""
	switch u.Path {
	case "/v1/artist":
		if artistID.MatchString(id) {
			kind = "artist"
		}
	case "/v1/album":
		if albumID.MatchString(id) {
			kind = "album"
		}
	}
	if kind == "" {
		return "", "", ""
	}
	origin := *u
	origin.Path, origin.RawPath, origin.RawQuery = "", "", ""
	fixed, e := Endpoint(&origin, u.Path, q)
	if e != nil || u.RawPath != "" {
		return "", "", ""
	}
	return fixed.String(), kind, id
}
func (p *Provider) Detail(u *url.URL, limit int) ([]byte, bool) {
	if p == nil {
		return nil, false
	}
	key, _, _ := detailKey(u)
	if key == "" {
		return nil, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.details.get(key, limit, time.Now())
	return v.data, ok
}
func (p *Provider) RememberDetail(u *url.URL, resp *http.Response, data []byte) {
	if p == nil || resp == nil || resp.StatusCode != 200 || resp.Uncompressed || resp.Header.Get("Retry-After") != "" || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") || len(data) > 2<<20 {
		return
	}
	typ, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || typ != "application/json" {
		return
	}
	key, kind, id := detailKey(u)
	if key == "" {
		return
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(data, &root) != nil || root["error"] != nil {
		return
	}
	var entity struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Title string `json:"title"`
	}
	if json.Unmarshal(root[kind], &entity) != nil || entity.ID != id || (kind == "artist" && entity.Name == "") || (kind == "album" && entity.Title == "") {
		return
	}
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.details.put(key, entry{data: data, expires: now.Add(detailTTL)}, detailBudget, now)
}

// Artwork references must be authorized and resolved by the caller before
// calling Artwork. Only validated CDN image bytes are shared, not references.
func (p *Provider) Artwork(raw string, limit int) ([]byte, string, bool) {
	if p == nil || ArtworkURL(raw) == nil {
		return nil, "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.images.get(raw, limit, time.Now())
	return v.data, v.mime, ok
}
func (p *Provider) RememberArtwork(raw, typ string, data []byte) {
	if p == nil || ArtworkURL(raw) == nil || len(data) > 4<<20 || (typ != "image/jpeg" && typ != "image/png" && typ != "image/webp") || http.DetectContentType(data) != typ {
		return
	}
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.images.put(raw, entry{data: data, mime: typ, expires: now.Add(imageTTL)}, imageBudget, now)
}
