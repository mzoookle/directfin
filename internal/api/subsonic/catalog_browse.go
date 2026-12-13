package subsonic

import (
	"context"
	"directfin/internal/library"
	"directfin/internal/musiccatalog"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const artistPrefix = "ytartist:"
const albumPrefix = "ytalbum:"
const catalogBrowseLimit = 100

var catalogArtistID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
var catalogAlbumID = regexp.MustCompile(`^MPREb_[A-Za-z0-9_-]{1,100}$`)

func IsCatalogArtist(id string) bool {
	v, ok := strings.CutPrefix(id, artistPrefix)
	return ok && catalogArtistID.MatchString(v)
}
func IsCatalogAlbum(id string) bool {
	v, ok := strings.CutPrefix(id, albumPrefix)
	return ok && catalogAlbumID.MatchString(v)
}
func (p *RemoteMusic) HasCatalog() bool      { return p != nil && p.catalog != nil }
func (p *RemoteMusic) CatalogCombined() bool { return p.HasCatalog() && p.mode == "combined" }

// Only bounded, metadata-only requests to the configured catalog origin.
func (p *RemoteMusic) catalogRequest(ctx context.Context, path string, q url.Values, out any, timeout time.Duration) error {
	if !p.HasCatalog() || !p.acquire(ctx) {
		return errors.New("catalog unavailable")
	}
	defer p.release()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	u, err := musiccatalog.Endpoint(p.catalog.origin, path, q)
	if err != nil {
		return err
	}
	return p.json(ctx, u, out)
}

type CatalogArtist struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Artwork string `json:"artworkUrl"`
}
type CatalogAlbum struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	ArtistID   string `json:"artistId"`
	Year       int    `json:"year"`
	TrackCount int    `json:"trackCount"`
	Artwork    string `json:"artworkUrl"`
}

func validCatalogText(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 1000 }
func (a CatalogArtist) valid() bool {
	return catalogArtistID.MatchString(a.ID) && validCatalogText(a.Name)
}
func (a CatalogAlbum) valid() bool {
	return catalogAlbumID.MatchString(a.ID) && validCatalogText(a.Title) && validCatalogText(a.Artist)
}
func (a CatalogArtist) Key() string { return artistPrefix + a.ID }
func (a CatalogAlbum) Key() string  { return albumPrefix + a.ID }
func (a CatalogArtist) Subsonic() map[string]any {
	m := map[string]any{"id": a.Key(), "name": a.Name, "albumCount": 0}
	if a.HasArtwork() {
		m["coverArt"] = a.Key()
	}
	return m
}
func (a CatalogAlbum) Subsonic() map[string]any {
	m := map[string]any{"id": a.Key(), "name": a.Title, "title": a.Title, "album": a.Title, "artist": a.Artist, "songCount": max(0, min(a.TrackCount, 10000)), "duration": 0, "isDir": true}
	if catalogArtistID.MatchString(a.ArtistID) {
		m["artistId"] = artistPrefix + a.ArtistID
	}
	if a.HasArtwork() {
		m["coverArt"] = a.Key()
	}
	if a.Year > 0 && a.Year <= 9999 {
		m["year"] = a.Year
	}
	return m
}
func validArtists(in []CatalogArtist, limit int) []CatalogArtist {
	out := []CatalogArtist{}
	seen := map[string]bool{}
	for _, a := range in {
		if a.valid() && !seen[a.ID] {
			seen[a.ID] = true
			out = append(out, a)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}
func validAlbums(in []CatalogAlbum, limit int) []CatalogAlbum {
	out := []CatalogAlbum{}
	seen := map[string]bool{}
	for _, a := range in {
		if a.valid() && !seen[a.ID] {
			seen[a.ID] = true
			out = append(out, a)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

// Discovery categories have independent limits and failures. Older sidecars
// return 404 and the local and existing song search paths remain usable.
func (p *RemoteMusic) Discover(ctx context.Context, query string, artists, albums bool) ([]CatalogArtist, []CatalogAlbum) {
	query = strings.TrimSpace(query)
	if !p.HasCatalog() || query == "" || len(query) > 200 {
		return nil, nil
	}
	var ar []CatalogArtist
	var al []CatalogAlbum
	var wg sync.WaitGroup
	q := url.Values{"q": {query}, "limit": {"30"}}
	if artists {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var v struct {
				Artists []CatalogArtist `json:"artists"`
			}
			if p.catalogRequest(ctx, "/v1/artists", q, &v, 4*time.Second) == nil {
				ar = validArtists(v.Artists, remoteResultLimit)
			}
		}()
	}
	if albums {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var v struct {
				Albums []CatalogAlbum `json:"albums"`
			}
			if p.catalogRequest(ctx, "/v1/albums", q, &v, 4*time.Second) == nil {
				al = validAlbums(v.Albums, remoteResultLimit)
			}
		}()
	}
	wg.Wait()
	p.rememberDiscoveryArt(ar, al)
	return ar, al
}
func (p *RemoteMusic) DiscoverWeb(ctx context.Context, query string, localArtists, localAlbums int) ([]CatalogArtist, []CatalogAlbum) {
	if !p.HasCatalog() {
		return nil, nil
	}
	return p.Discover(ctx, query, p.mode == "combined" || localArtists == 0, p.mode == "combined" || localAlbums == 0)
}
func (p *RemoteMusic) BrowseArtist(ctx context.Context, id string) (CatalogArtist, []CatalogAlbum, error) {
	var v struct {
		Artist CatalogArtist  `json:"artist"`
		Albums []CatalogAlbum `json:"albums"`
	}
	if !IsCatalogArtist(id) {
		return v.Artist, nil, errors.New("invalid artist")
	}
	raw := strings.TrimPrefix(id, artistPrefix)
	if err := p.catalogRequest(ctx, "/v1/artist", url.Values{"id": {raw}}, &v, 10*time.Second); err != nil || !v.Artist.valid() || v.Artist.ID != raw {
		return CatalogArtist{}, nil, errors.New("artist unavailable")
	}
	releases := validAlbums(v.Albums, catalogBrowseLimit)
	p.rememberDiscoveryArt([]CatalogArtist{v.Artist}, releases)
	return v.Artist, releases, nil
}

// A local artist may be enriched only when the catalog returns exactly one
// exact name match. Ambiguous names remain separate discoverable artists.
func (p *RemoteMusic) AlbumsForLocalArtist(ctx context.Context, name string) []CatalogAlbum {
	if !p.CatalogCombined() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ar, _ := p.Discover(ctx, name, true, false)
	var id string
	for _, a := range ar {
		if normalizedArtist(a.Name) == normalizedArtist(name) {
			if id != "" {
				return nil
			}
			id = a.Key()
		}
	}
	if id == "" {
		return nil
	}
	_, al, err := p.BrowseArtist(ctx, id)
	if err != nil {
		return nil
	}
	return al
}
func LocalAlbumsForArtist(m *library.Music, name string) []*library.Album {
	var out []*library.Album
	if m == nil {
		return out
	}
	key := normalizedArtist(name)
	if key == "" {
		return out
	}
	for _, a := range m.Albums {
		if a != nil && normalizedArtist(a.Artist) == key {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := normalizeMusicText(out[i].Name), normalizeMusicText(out[j].Name)
		if a == b {
			return out[i].ID < out[j].ID
		}
		return a < b
	})
	return out
}

type CatalogAlbumTrack struct {
	Remote           RemoteTrack
	Local            *library.Track
	Number, Duration int
	metadata         catalogSong
}

func (t CatalogAlbumTrack) RemoteSong() map[string]any {
	v := t.metadata.video()
	m := v.song()
	m["track"] = t.Number
	return m
}

// Local matches must agree on album, artist, title and duration (within 3s).
// Never swap a remaster/live/remix just because a title matches.
func localAlbumMatch(m *library.Music, s catalogSong, year int, used map[string]bool) *library.Track {
	if m == nil {
		return nil
	}
	var best *library.Track
	key := remoteKey(s.Title, s.Artist)
	if key == "" || s.Album == "" {
		return nil
	}
	for _, t := range m.Tracks {
		if t == nil || used[t.ID] || remoteKey(t.Title, t.Artist) != key || normalizeMusicText(t.Album) != normalizeMusicText(s.Album) || t.Duration <= 0 || t.Duration-s.Duration > 3 || s.Duration-t.Duration > 3 || year > 0 && t.Year > 0 && year != t.Year {
			continue
		}
		if best == nil || t.ID < best.ID {
			best = t
		}
	}
	return best
}
func (p *RemoteMusic) BrowseAlbum(ctx context.Context, id string, m *library.Music) (CatalogAlbum, []CatalogAlbumTrack, error) {
	var v struct {
		Album CatalogAlbum  `json:"album"`
		Songs []catalogSong `json:"songs"`
	}
	if !IsCatalogAlbum(id) {
		return v.Album, nil, errors.New("invalid album")
	}
	raw := strings.TrimPrefix(id, albumPrefix)
	if err := p.catalogRequest(ctx, "/v1/album", url.Values{"id": {raw}}, &v, 10*time.Second); err != nil || !v.Album.valid() || v.Album.ID != raw {
		return CatalogAlbum{}, nil, errors.New("album unavailable")
	}
	p.rememberDiscoveryArt(nil, []CatalogAlbum{v.Album})
	out := []CatalogAlbumTrack{}
	used := map[string]bool{}
	positions := map[int]bool{}
	for _, s := range v.Songs {
		if len(out) >= catalogBrowseLimit {
			break
		}
		if s.Number < 1 || s.Number > catalogBrowseLimit || positions[s.Number] {
			continue
		}
		s.Album, s.AlbumID = v.Album.Title, raw
		if v.Album.HasArtwork() {
			s.Artwork = v.Album.Artwork
		}
		if !catalogArtistID.MatchString(s.ArtistID) && normalizedArtist(s.Artist) == normalizedArtist(v.Album.Artist) {
			s.ArtistID = v.Album.ArtistID
		}
		if !s.valid() {
			continue
		}
		positions[s.Number] = true
		p.catalog.remember(s)
		t := localAlbumMatch(m, s, v.Album.Year, used)
		if t != nil {
			used[t.ID] = true
		}
		out = append(out, CatalogAlbumTrack{Remote: RemoteTrack{ID: remotePrefix + s.ID, Title: s.Title, Artist: s.Artist, Album: s.Album, Catalog: true}, Local: t, Number: s.Number, Duration: s.Duration, metadata: s})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return v.Album, out, nil
}
