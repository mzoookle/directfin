package invidious

import (
	"context"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const radioLimit = 20
const radioDeadline = 4 * time.Second

func radioMode(r *http.Request) string {
	if !musicMode(r) {
		return ""
	}
	h := r.Header.Values(MusicSourceHeader)
	if len(h) == 1 && (h[0] == "local" || h[0] == "combined") {
		return h[0]
	}
	return ""
}

func (c *musicCatalog) admitRadio() bool {
	select {
	case c.radioSlots <- struct{}{}:
		return true
	default:
		return false
	}
}
func (c *musicCatalog) releaseRadio() { <-c.radioSlots }

func trackRecording(t *library.Track) recordingKey {
	return recordingKey{searchText(t.Title), searchText(t.Artist), searchText(t.Album), t.Duration}
}
func songRecording(s catalogSong) recordingKey {
	return recordingKey{searchText(s.Title), searchText(s.Artist), searchText(s.Album), s.Duration}
}

// Keep only the best bounded set, independent of iteration order. Exact artist
// and album are stronger signals than genre; compilation album names alone
// are insufficient. No unrelated random tracks are added.
func (v *localView) localRelated(seed *library.Track) []any {
	type candidate struct {
		t    *library.Track
		rank int
	}
	best := make([]candidate, 0, radioLimit+1)
	seedKey := trackRecording(seed)
	less := func(a, b candidate) bool {
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.t.ID < b.t.ID
	}
	for _, t := range v.music.Tracks {
		if !v.playable(t) || t.ID == seed.ID || sameRecording(seedKey, trackRecording(t)) {
			continue
		}
		rank := 3
		if seedKey.artist != "" && searchText(t.Artist) == seedKey.artist {
			rank = 1
			if seed.AlbumID != "" && t.AlbumID == seed.AlbumID {
				rank = 0
			}
		} else if g := searchText(seed.Genre); g != "" && g != "unknown" && searchText(t.Genre) == g {
			rank = 2
		}
		if rank == 3 {
			continue
		}
		item := candidate{t, rank}
		i := sort.Search(len(best), func(i int) bool { return !less(best[i], item) })
		if i >= radioLimit {
			continue
		}
		best = append(best, candidate{})
		copy(best[i+1:], best[i:])
		best[i] = item
		if len(best) > radioLimit {
			best = best[:radioLimit]
		}
	}
	out := make([]any, 0, len(best))
	keys := make([]recordingKey, 0, len(best))
	for _, x := range best {
		k := trackRecording(x.t)
		duplicate := false
		for _, prev := range keys {
			if sameRecording(k, prev) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, v.trackRow(x.t))
			keys = append(keys, k)
		}
	}
	return out
}

// A local recording may seed the public radio only after an exact, unique
// title/artist/album/duration match. Never send synthetic IDs upstream.
func (c *musicCatalog) remoteRadioSeed(ctx context.Context, t *library.Track) string {
	q := strings.TrimSpace(t.Artist + " " + t.Title)
	if !validCatalogText(q) || len(q) > 200 {
		return ""
	}
	key := trackRecording(t)
	id := ""
	for _, s := range c.songs(ctx, q) {
		if localTrackPattern.MatchString(s.ID) || !sameRecording(key, songRecording(s)) {
			continue
		}
		if id != "" && id != s.ID {
			return ""
		}
		id = s.ID
	}
	return id
}
func (c *musicCatalog) radioSongs(ctx context.Context, id string) []catalogSong {
	if !catalogVideoID.MatchString(id) || localTrackPattern.MatchString(id) {
		return nil
	}
	var p struct {
		Songs []json.RawMessage `json:"songs"`
	}
	if json.Unmarshal(c.fetch(ctx, "/v1/radio", url.Values{"id": {id}, "limit": {"20"}}), &p) != nil {
		return nil
	}
	seen := map[string]bool{id: true}
	out := make([]catalogSong, 0, radioLimit)
	for _, raw := range p.Songs {
		var s catalogSong
		if json.Unmarshal(raw, &s) != nil || !s.valid() || localTrackPattern.MatchString(s.ID) || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		out = append(out, s)
		if len(out) == radioLimit {
			break
		}
	}
	return out
}

// Match a bounded radio list against the local index in a single scan. A
// duplicate owned recording is ambiguous and stays remote. No shared cache
// receives the private substitutions.
func (v *localView) radioMatches(songs []catalogSong) map[string]*library.Track {
	keys := make(map[recordingKey][]string, len(songs))
	for _, s := range songs {
		k := songRecording(s)
		if k.album == "" {
			continue
		}
		keys[k] = append(keys[k], s.ID)
	}
	matches := map[string]*library.Track{}
	ambiguous := map[string]bool{}
	for _, t := range v.music.Tracks {
		if !v.playable(t) {
			continue
		}
		k := trackRecording(t)
		if k.title == "" || k.artist == "" || k.album == "" {
			continue
		}
		for d := -3; d <= 3; d++ {
			candidate := k
			candidate.duration += d
			for _, id := range keys[candidate] {
				if ambiguous[id] {
					continue
				}
				if matches[id] != nil {
					delete(matches, id)
					ambiguous[id] = true
				} else {
					matches[id] = t
				}
			}
		}
	}
	return matches
}

func eligibleRadioRow(m map[string]any) bool {
	id := stringField(m, "videoId")
	return catalogVideoID.MatchString(id) && !localTrackPattern.MatchString(id) && m["isListed"] != false && m["isPrivate"] != true && m["paid"] != true && m["premium"] != true && m["liveNow"] != true && m["isUpcoming"] != true && m["error"] == nil
}

// Preserve canonical restrictions when a catalog recommendation overlaps an
// upstream row. Catalog-only candidates are verified by the client via the
// normal video endpoint before playback.
func (c *musicCatalog) radioRows(v *localView, songs []catalogSong, canonical []any, seedID string, seedKey recordingKey) []any {
	matches := v.radioMatches(songs)
	original := map[string]map[string]any{}
	blocked := map[string]bool{}
	for _, raw := range canonical {
		if m, ok := raw.(map[string]any); ok {
			id := stringField(m, "videoId")
			if !eligibleRadioRow(m) {
				blocked[id] = true
			} else if original[id] == nil {
				original[id] = m
			}
		}
	}
	out := make([]any, 0, radioLimit)
	seen := map[string]bool{seedID: true}
	used := make([]recordingKey, 0, radioLimit)
	add := func(row map[string]any, k recordingKey) {
		id := stringField(row, "videoId")
		if len(out) >= radioLimit || seen[id] || sameRecording(seedKey, k) {
			return
		}
		for _, prev := range used {
			if sameRecording(prev, k) {
				return
			}
		}
		seen[id] = true
		used = append(used, k)
		out = append(out, row)
	}
	for _, s := range songs {
		if blocked[s.ID] || seen[s.ID] {
			continue
		}
		k := songRecording(s)
		if t := matches[s.ID]; t != nil {
			add(v.trackRow(t), k)
		} else if row := original[s.ID]; row != nil {
			add(row, k)
		} else {
			add(c.songRow(s), k)
		}
		seen[s.ID] = true
	}
	for _, raw := range canonical {
		if m, ok := raw.(map[string]any); ok && eligibleRadioRow(m) && !blocked[stringField(m, "videoId")] {
			add(m, recording(m))
		}
	}
	return out
}

func (a *Adapter) localRecommendations(r *http.Request, subject GrantSubject, v *localView, seed *library.Track) ([]any, int) {
	mode := radioMode(r)
	if mode == "" {
		return nil, 0
	}
	// A busy recommendation path must not make otherwise playable metadata fail.
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return nil, 0
	}
	local := v.localRelated(seed)
	if mode == "combined" && a.catalog != nil && a.catalog.admitRadio() {
		defer a.catalog.releaseRadio()
		ctx, cancel := context.WithTimeout(r.Context(), radioDeadline)
		defer cancel()
		if id := a.catalog.remoteRadioSeed(ctx, seed); id != "" {
			songs := a.catalog.radioSongs(ctx, id)
			if len(songs) > 0 && ctx.Err() == nil {
				remote := a.catalog.radioRows(v, songs, nil, LocalTrackID(seed.ID), trackRecording(seed))
				// Keep the catalog's ordering first, then fill remaining slots locally.
				seen := map[string]bool{}
				keys := []recordingKey{}
				for _, raw := range remote {
					row := raw.(map[string]any)
					seen[stringField(row, "videoId")] = true
					keys = append(keys, recording(row))
				}
				for _, raw := range local {
					if len(remote) >= radioLimit {
						break
					}
					row := raw.(map[string]any)
					if seen[stringField(row, "videoId")] {
						continue
					}
					k := recording(row)
					duplicate := false
					for _, prev := range keys {
						if sameRecording(k, prev) {
							duplicate = true
							break
						}
					}
					if !duplicate {
						remote = append(remote, row)
						keys = append(keys, k)
					}
				}
				local = remote
			}
		}
	}
	if status := a.localAllowed(r, subject); status != 0 {
		return nil, status
	}
	return local, 0
}

// Run only after canonical video metadata and playback URLs were validated.
// No catalog lookup for ordinary video, restricted seeds, or remote-only
// accounts. A catalog outage leaves canonical recommendations intact.
func (a *Adapter) enrichRemoteRecommendations(r *http.Request, subject GrantSubject, body []byte) []byte {
	if radioMode(r) != "combined" || a.local == nil || a.catalog == nil {
		return body
	}
	var m map[string]any
	if json.Unmarshal(body, &m) != nil || !eligibleRadioRow(m) || stringField(m, "videoId") != strings.TrimPrefix(r.URL.Path, "/api/v1/videos/") || !strings.EqualFold(strings.TrimSpace(stringField(m, "genre")), "Music") {
		return body
	}
	if a.localAllowed(r, subject) != 0 {
		return body
	}
	v, status := a.local.view()
	if status != 0 {
		return body
	}
	if !a.catalog.admitRadio() {
		return body
	}
	defer a.catalog.releaseRadio()
	ctx, cancel := context.WithTimeout(r.Context(), radioDeadline)
	defer cancel()
	songs := a.catalog.radioSongs(ctx, stringField(m, "videoId"))
	if len(songs) == 0 || ctx.Err() != nil {
		return body
	}
	canonical, _ := m["recommendedVideos"].([]any)
	m["recommendedVideos"] = a.catalog.radioRows(v, songs, canonical, stringField(m, "videoId"), recording(m))
	if a.localAllowed(r, subject) != 0 {
		return body
	}
	data, err := json.Marshal(m)
	if err != nil || len(data) > maxBody {
		return body
	}
	return data
}
