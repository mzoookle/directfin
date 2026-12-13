package invidious

import (
	"context"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// Combined artist browsing may disclose the local artist's name as a search
// term to the configured public music catalog. No local track, album, path,
// identifier or user credential is sent. Local-only browsing never does this.
func combinedReleases(r *http.Request) bool {
	modes := r.Header.Values(MusicSourceHeader)
	return musicMode(r) && len(modes) == 1 && modes[0] == "combined"
}

// Corroborate a candidate with at least two distinct matching recordings on
// one owned album. Names alone are not identity. This is still metadata-based
// evidence, not fingerprinting or an authoritative artist identity mapping.
func (v *localView) corroboratesRelease(ar *library.Artist, remote cachedAlbum) bool {
	if searchText(remote.Album.Artist) != searchText(ar.Name) {
		return false
	}
	for _, al := range v.artistAlbums(ar) {
		if searchText(al.Name) != searchText(remote.Album.Title) {
			continue
		}
		matched := map[string]bool{}
		used := map[string]bool{}
		for _, t := range v.albumTracks(al) {
			if searchText(t.Artist) != searchText(ar.Name) {
				continue
			}
			key := recordingKey{searchText(t.Title), searchText(t.Artist), searchText(t.Album), t.Duration}
			if matched[key.title] {
				continue
			}
			for _, s := range remote.Songs {
				if used[s.ID] || localTrackPattern.MatchString(s.ID) {
					continue
				}
				candidate := recordingKey{searchText(s.Title), searchText(s.Artist), searchText(s.Album), s.Duration}
				if sameRecording(key, candidate) {
					matched[key.title] = true
					used[s.ID] = true
					if len(matched) >= 2 {
						return true
					}
					break
				}
			}
		}
	}
	return false
}

func (c *musicCatalog) relatedLocalReleases(ctx context.Context, v *localView, ar *library.Artist, room int) []any {
	if c == nil || room <= 0 || !validCatalogText(ar.Name) || len(ar.Name) > 200 {
		return nil
	}
	name := searchText(ar.Name)
	// Ambiguous local names also fail closed.
	for _, other := range v.music.Artists {
		if other != nil && other.ID != ar.ID && searchText(other.Name) == name {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var p struct {
		Artists []discoveryArtist `json:"artists"`
	}
	if json.Unmarshal(c.fetch(ctx, "/v1/artists", url.Values{"q": {ar.Name}, "limit": {"20"}}), &p) != nil {
		return nil
	}
	id := ""
	for _, candidate := range p.Artists {
		if !catalogArtistID.MatchString(candidate.ID) || localArtistPattern.MatchString(candidate.ID) || searchText(candidate.Name) != name {
			continue
		}
		if id != "" && id != candidate.ID {
			return nil
		}
		id = candidate.ID
	}
	if id == "" {
		return nil
	}
	artist, releases, ok := c.artistDetail(ctx, id)
	if !ok || searchText(artist.Name) != name {
		return nil
	}
	// Prefer candidates with an owned album title, so the existing four-lookup
	// budget can establish corroboration before spending it on other releases.
	owned := map[string]bool{}
	for _, al := range v.artistAlbums(ar) {
		if v.playableAlbumCount(al) > 0 {
			owned[searchText(al.Name)] = true
		}
	}
	var matching, additional []discoveryAlbum
	for _, al := range releases {
		if !al.valid() || al.ArtistID != id || searchText(al.Artist) != name {
			continue
		}
		if owned[searchText(al.Title)] {
			matching = append(matching, al)
		} else {
			additional = append(additional, al)
		}
	}
	if len(matching) == 0 {
		return nil
	}
	rows := c.resolveAlbums(ctx, append(matching, additional...))
	corroborated := false
	out := []any{}
	seen := map[string]bool{}
	for _, row := range rows {
		pid, _ := row["playlistId"].(string)
		if !catalogPlaylistID.MatchString(pid) || localAlbumPattern.MatchString(pid) || seen[pid] || row["authorId"] != id {
			continue
		}
		detail, ok := c.album(pid)
		if !ok || detail.Album.ArtistID != id || searchText(detail.Album.Artist) != name || len(detail.Songs) == 0 {
			continue
		}
		// Never use a catalog album that contains a synthetic local track alias.
		safe := true
		for _, song := range detail.Songs {
			if localTrackPattern.MatchString(song.ID) {
				safe = false
				break
			}
		}
		if !safe {
			continue
		}
		if v.corroboratesRelease(ar, detail) {
			corroborated = true
		}
		seen[pid] = true
		if len(out) < room {
			out = append(out, row)
		}
	}
	if !corroborated || ctx.Err() != nil {
		return nil
	}
	return out
}
