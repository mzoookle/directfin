package invidious

import (
	"directfin/internal/library"
	"sort"
	"strings"
)

// Entity matching is deliberately not identity matching: two artists with the
// same name or two editions of an album may be different entities. Keep both
// sources discoverable until a stronger cross-catalog identity is available.
func entityMatches(hay string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(hay, word) {
			return false
		}
	}
	return true
}

// Check the same snapshot and membership rules as album detail. Count distinct
// playable tracks without sorting the entire album for every search result.
func (v *localView) playableAlbumCount(al *library.Album) int {
	if al == nil || al.ID == "" || v.album(LocalAlbumID(al.ID)) != al {
		return 0
	}
	seen := make(map[string]bool)
	for _, t := range al.Tracks {
		if v.playable(t) && t.AlbumID == al.ID {
			seen[t.ID] = true
		}
	}
	return len(seen)
}

func (v *localView) searchEntities(query, kind string, page int) []any {
	term := searchText(query)
	words := strings.Fields(term)
	rows := []any{}
	if len(words) == 0 || page < 1 || page > 1000 {
		return rows
	}
	type hit struct {
		id, name, artist string
		rank, count      int
	}
	hits := []hit{}
	switch kind {
	case "channel":
		for id, ar := range v.music.Artists {
			if ar == nil || ar.ID != id || v.artist(LocalArtistID(id)) != ar {
				continue
			}
			name := searchText(ar.Name)
			if name == "" || !entityMatches(name, words) {
				continue
			}
			// Don't publish empty or dangling artists. Check only albums owned
			// by this artist in the immutable snapshot.
			playable := false
			for _, al := range ar.Albums {
				if al != nil && al.ArtistID == id && v.playableAlbumCount(al) > 0 {
					playable = true
					break
				}
			}
			if !playable {
				continue
			}
			rank := 1
			if name == term {
				rank = 0
			}
			hits = append(hits, hit{id: id, name: name, rank: rank})
		}
	case "playlist":
		for id, al := range v.music.Albums {
			if al == nil || al.ID != id {
				continue
			}
			name, artist := searchText(al.Name), searchText(al.Artist)
			if name == "" || !entityMatches(name+" "+artist, words) {
				continue
			}
			count := v.playableAlbumCount(al)
			if count == 0 {
				continue
			}
			rank := 2
			if name == term {
				rank = 0
			} else if artist == term {
				rank = 1
			}
			hits = append(hits, hit{id: id, name: name, artist: artist, rank: rank, count: count})
		}
	default:
		return rows
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.artist != b.artist {
			return a.artist < b.artist
		}
		if a.name != b.name {
			return a.name < b.name
		}
		return a.id < b.id
	})
	start := min((page-1)*localSearchPageSize, len(hits))
	end := min(start+localSearchPageSize, len(hits))
	for _, h := range hits[start:end] {
		if kind == "channel" {
			rows = append(rows, v.artistRow(v.music.Artists[h.id]))
		} else {
			rows = append(rows, v.albumRow(v.music.Albums[h.id], h.count))
		}
	}
	return rows
}

// Synthetic identifiers are only issued from the local index. An upstream
// result must never impersonate a local resource, including in remote mode.
func reservedSearchRow(raw any) bool {
	m, ok := raw.(map[string]any)
	if !ok {
		return false
	}
	switch m["type"] {
	case "video":
		id, _ := m["videoId"].(string)
		return localTrackPattern.MatchString(id)
	case "channel":
		id, _ := m["authorId"].(string)
		return localArtistPattern.MatchString(id)
	case "playlist":
		id, _ := m["playlistId"].(string)
		return localAlbumPattern.MatchString(strings.TrimPrefix(id, "VL"))
	}
	return false
}
func filterReservedSearchRows(rows []any) []any {
	out := rows[:0]
	for _, row := range rows {
		if !reservedSearchRow(row) {
			out = append(out, row)
		}
	}
	return out
}
