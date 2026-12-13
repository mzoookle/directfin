package invidious

import (
	"context"
	"directfin/internal/musiccatalog"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// CatalogHeader is an opt-in presentation preference, never an authorization
// mechanism. Videre uses identical query parameters for video and music.
const CatalogHeader = "X-Directfin-Catalog"
const catalogSongLimit = 20
const catalogBodyLimit = 1 << 20

var catalogVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var catalogArtistID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)

type musicCatalog struct {
	origin     *url.URL
	client     *http.Client
	slots      chan struct{}
	radioSlots chan struct{}
	details    detailCache
	shared     *musiccatalog.Provider
}

func newMusicCatalog(raw string) (*musicCatalog, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := playbackOrigin(raw)
	if err != nil {
		return nil, errors.New("DIRECTFIN_YTMUSIC_API_URL must be an HTTP(S) origin")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.MaxConnsPerHost = 4
	tr.MaxIdleConnsPerHost = 4
	return &musicCatalog{origin: u, client: &http.Client{Transport: tr, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, slots: make(chan struct{}, 4), radioSlots: make(chan struct{}, 2)}, nil
}

func musicSearchRequest(r *http.Request) bool {
	if r.URL.Path != "/api/v1/search" {
		return false
	}
	if v := r.Header.Values(CatalogHeader); len(v) != 1 || v[0] != "music" {
		return false
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return false
	}
	// The sidecar has no pagination, regional filtering or video/date sorting.
	// Never reinterpret a filtered query or replace upstream later pages.
	for k, v := range q {
		if len(v) != 1 {
			return false
		}
		switch k {
		case "q", "type", "page", "region":
		default:
			return false
		}
	}
	term := strings.TrimSpace(q.Get("q"))
	if term == "" || len(term) > 200 || strings.IndexFunc(term, unicode.IsControl) >= 0 {
		return false
	}
	if page := q.Get("page"); page != "" && page != "1" {
		return false
	}
	switch q.Get("type") {
	case "", "all", "video", "channel", "playlist":
		return true
	}
	return false
}

type catalogSong struct {
	ID       string `json:"videoId"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Duration int    `json:"durationSeconds"`
	Number   int    `json:"trackNumber"`
	ArtistID string `json:"artistId"`
	Artwork  string `json:"artworkUrl"`
}

func validCatalogText(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 1000 && strings.IndexFunc(s, unicode.IsControl) < 0
}
func (s catalogSong) valid() bool {
	return catalogVideoID.MatchString(s.ID) && validCatalogText(s.Title) && validCatalogText(s.Artist) && s.Duration > 0 && s.Duration <= 86400
}
func (s catalogSong) row() map[string]any {
	// Use real video IDs and the existing authenticated thumbnail route. Never
	// expose arbitrary sidecar artwork URLs or invent distributor descriptions.
	row := map[string]any{"type": "video", "videoId": s.ID, "title": s.Title, "author": s.Artist, "lengthSeconds": s.Duration,
		"videoThumbnails": []any{map[string]any{"quality": "medium", "url": "/vi/" + s.ID + "/mqdefault.jpg", "width": 320, "height": 180}}}
	music := map[string]any{"title": s.Title, "artist": s.Artist}
	if validCatalogText(s.Album) {
		music["album"] = s.Album
	}
	if catalogArtistID.MatchString(s.ArtistID) {
		row["authorId"] = s.ArtistID
		row["authorUrl"] = "/channel/" + s.ArtistID
		music["artistCredits"] = []any{map[string]any{"name": s.Artist, "id": s.ArtistID}}
	}
	row["musicMetadata"] = music
	return row
}

func (c *musicCatalog) fetch(ctx context.Context, path string, query url.Values) []byte {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	u, err := musiccatalog.Endpoint(c.origin, path, query)
	if err != nil {
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	if body, ok := c.shared.Detail(u, catalogBodyLimit); ok {
		return body
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	body, err := musiccatalog.ReadBody(res, catalogBodyLimit, true)
	if err != nil {
		return nil
	}
	c.shared.RememberDetail(u, res, body)
	return body
}

func (c *musicCatalog) songs(ctx context.Context, query string) []catalogSong {
	body := c.fetch(ctx, "/v1/search", url.Values{"q": {strings.TrimSpace(query)}, "limit": {"20"}})
	var payload struct {
		Songs []json.RawMessage `json:"songs"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil
	}
	out := make([]catalogSong, 0, catalogSongLimit)
	seen := map[string]bool{}
	for _, raw := range payload.Songs {
		var song catalogSong
		if json.Unmarshal(raw, &song) != nil || !song.valid() || seen[song.ID] {
			continue
		}
		seen[song.ID] = true
		out = append(out, song)
		if len(out) >= catalogSongLimit {
			break
		}
	}
	return out
}

// Only the first page is enriched. Preserve upstream non-song rows and order,
// except duplicate video IDs; subsequent pages remain upstream-owned.
func (c *musicCatalog) mergeSearch(ctx context.Context, query string, rows []any) []any {
	songs := c.songs(ctx, query)
	if len(songs) == 0 {
		return nil
	}
	// Keep canonical metadata when the same recording is present in both lists.
	canonical := map[string]map[string]any{}
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok && m["type"] == "video" {
			if id, ok := m["videoId"].(string); ok && catalogVideoID.MatchString(id) && canonical[id] == nil {
				canonical[id] = m
			}
		}
	}
	out := make([]any, 0, len(rows)+len(songs))
	seen := map[string]bool{}
	remaining := max(0, 50-len(rows))
	for _, song := range songs {
		if canonical[song.ID] == nil {
			if remaining == 0 {
				continue
			}
			remaining--
		}
		seen[song.ID] = true
		m := c.songRow(song)
		if orig := canonical[song.ID]; orig != nil {
			// Do not change visibility, age restrictions, uploader identity or other
			// canonical properties. Attach catalog labels and preserve actual fields.
			copy := make(map[string]any, len(orig)+1)
			for k, v := range orig {
				copy[k] = v
			}
			if copy["musicMetadata"] == nil {
				copy["musicMetadata"] = m["musicMetadata"]
			}
			m = copy
		}
		out = append(out, m)
	}
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok && m["type"] == "video" {
			if id, ok := m["videoId"].(string); ok && seen[id] {
				continue
			}
		}
		out = append(out, row)
	}
	return out
}
