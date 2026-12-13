package invidious

import (
	"directfin/internal/library"
	"net/http"
	"strings"
)

// Accept only a complete canonical first page, corroborated by a catalog
// album already discovered by the caller or another authenticated client.
// Do not infer missing positions, reconcile unknown editions, or fetch more
// catalog data on playback. A cache miss is an ordinary remote album.
func canonicalAlbumTracks(m map[string]any, remote cachedAlbum) ([]any, bool) {
	a := remote.Album
	rows, ok := m["videos"].([]any)
	if !ok || m["playlistId"] != a.PlaylistID || m["isListed"] == false || m["type"] == "invidiousPlaylist" || a.TrackCount < 2 || a.TrackCount > localPageSize || len(rows) != a.TrackCount || len(remote.Songs) != len(rows) || searchText(stringField(m, "title")) != searchText(a.Title) || searchText(stringField(m, "author")) != searchText(a.Artist) || !catalogArtistID.MatchString(a.ArtistID) || localArtistPattern.MatchString(a.ArtistID) {
		return nil, false
	}
	if n, ok := m["videoCount"].(float64); !ok || n != float64(len(rows)) {
		return nil, false
	}
	if (m["authorId"] != a.ArtistID && m["authordId"] != a.ArtistID) ||
		(stringField(m, "authorId") != "" && m["authorId"] != a.ArtistID) ||
		(stringField(m, "authordId") != "" && m["authordId"] != a.ArtistID) {
		return nil, false
	}
	seen := map[string]bool{}
	for i, raw := range rows {
		row, ok := raw.(map[string]any)
		s := remote.Songs[i]
		if !ok || !s.valid() || s.Number != i+1 || seen[s.ID] || localTrackPattern.MatchString(s.ID) || row["videoId"] != s.ID || row["isListed"] == false || row["isPrivate"] == true || row["paid"] == true || row["premium"] == true || row["liveNow"] == true || row["isUpcoming"] == true || searchText(s.Album) != searchText(a.Title) {
			return nil, false
		}
		if n, ok := row["lengthSeconds"].(float64); !ok || n <= 0 || n-float64(s.Duration) > 3 || float64(s.Duration)-n > 3 {
			return nil, false
		}
		seen[s.ID] = true
	}
	return rows, true
}

func stringField(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// Every owned track must agree with its numbered remote position, and at
// least two distinct recordings must corroborate the edition. Do not merge
// multi-disc editions or albums with missing/duplicate positions yet.
func (v *localView) matchingAlbumTracks(remote cachedAlbum) map[int]*library.Track {
	a := remote.Album
	var chosen map[int]*library.Track
	for _, al := range v.music.Albums {
		if al == nil || v.album(LocalAlbumID(al.ID)) != al || searchText(al.Name) != searchText(a.Title) || searchText(al.Artist) != searchText(a.Artist) || (a.Year > 0 && al.Year > 0 && a.Year != al.Year) {
			continue
		}
		if len(al.Tracks) < 2 || len(al.Tracks) > len(remote.Songs) {
			continue
		}
		tracks := v.albumTracks(al)
		if len(tracks) != len(al.Tracks) {
			continue
		}
		matches := map[int]*library.Track{}
		titles := map[string]bool{}
		valid := true
		for _, t := range tracks {
			pos := t.Number - 1
			if t.Disc < 0 || t.Disc > 1 || pos < 0 || pos >= len(remote.Songs) || matches[pos] != nil {
				valid = false
				break
			}
			s := remote.Songs[pos]
			k := recordingKey{searchText(t.Title), searchText(t.Artist), searchText(t.Album), t.Duration}
			other := recordingKey{searchText(s.Title), searchText(s.Artist), searchText(s.Album), s.Duration}
			if !sameRecording(k, other) {
				valid = false
				break
			}
			matches[pos] = t
			titles[k.title] = true
		}
		if !valid || len(titles) < 2 {
			continue
		}
		if chosen != nil {
			return nil
		} // ambiguous owned editions
		chosen = matches
	}
	return chosen
}

func (a *Adapter) reconcileAlbum(r *http.Request, subject GrantSubject, canonical map[string]any) int {
	if a.local == nil || a.catalog == nil || !combinedReleases(r) {
		return 0
	}
	kind, id := detailTarget(r)
	if kind != "album" || localAlbumPattern.MatchString(id) {
		return 0
	}
	// A fields projection may omit evidence or change the expected output.
	if strings.TrimSpace(r.URL.Query().Get("fields")) != "" {
		return 0
	}
	remote, ok := a.catalog.album(id)
	if !ok {
		return 0
	}
	rows, ok := canonicalAlbumTracks(canonical, remote)
	if !ok {
		return 0
	}
	if status := a.localAllowed(r, subject); status != 0 {
		if status == 403 {
			return 0
		} // remote-only accounts see the canonical album
		return status
	}
	v, status := a.local.view()
	if status != 0 {
		return 0
	}
	matches := v.matchingAlbumTracks(remote)
	if len(matches) == 0 {
		return 0
	}
	// Revalidate before publishing private identifiers. Never write substitutions
	// into shared catalog entries or upstream response caches.
	if status = a.localAllowed(r, subject); status != 0 {
		return status
	}
	for pos, t := range matches {
		original := rows[pos].(map[string]any)
		replacement := v.trackRow(t)
		replacement["index"] = pos
		if index, ok := original["index"]; ok {
			replacement["index"] = index
		}
		if indexID, ok := original["indexId"].(string); ok {
			replacement["indexId"] = indexID
		}
		rows[pos] = replacement
	}
	return 0
}
