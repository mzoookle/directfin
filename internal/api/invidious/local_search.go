package invidious

import (
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// MusicSourceHeader selects search presentation only; never grants access.
const MusicSourceHeader = "X-Directfin-Music-Source"
const localSearchPageSize = 20
const combinedSearchLimit = 50

var searchPunctuation = strings.NewReplacer("–", "-", "—", "-", "’", "'", "‘", "'")

func searchText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(searchPunctuation.Replace(s))), " ")
}

func (v *localView) searchTracks(query string, page int) []any {
	normalized := searchText(query)
	words := strings.Fields(normalized)
	type match struct {
		track         *library.Track
		title, artist string
		rank          int
	}
	matches := make([]match, 0)
	for _, t := range v.music.Tracks {
		if !v.playable(t) {
			continue
		}
		title, artist := searchText(t.Title), searchText(t.Artist)
		hay := strings.Join([]string{title, artist, searchText(t.Album), searchText(t.AlbumArtist)}, " ")
		ok := true
		for _, word := range words {
			if !strings.Contains(hay, word) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		rank := 2
		if title == normalized {
			rank = 0
		} else if artist == normalized {
			rank = 1
		}
		matches = append(matches, match{t, title, artist, rank})
	}
	// Stable ranking across map iterations; exact title first, then artist/title.
	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.artist != b.artist {
			return a.artist < b.artist
		}
		if a.title != b.title {
			return a.title < b.title
		}
		return a.track.ID < b.track.ID
	})
	start := min((page-1)*localSearchPageSize, len(matches))
	end := min(start+localSearchPageSize, len(matches))
	rows := make([]any, 0, end-start)
	for _, t := range matches[start:end] {
		rows = append(rows, v.trackRow(t.track))
	}
	return rows
}

func writeLocalSearch(w http.ResponseWriter, rows []any) {
	body, err := json.Marshal(rows)
	if err != nil || len(body) > maxBody {
		fail(w, 503, "local search unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// Returns the admitted local first page for combined searches, or handles a
// local-only request completely. Do not forward local-only search terms upstream.
func (a *Adapter) prepareLocalSearch(w http.ResponseWriter, r *http.Request, subject GrantSubject) ([]any, bool) {
	if r.URL.Path != "/api/v1/search" && r.URL.Path != "/api/v1/search/suggestions" {
		return nil, false
	}
	modes := r.Header.Values(MusicSourceHeader)
	if len(modes) == 0 {
		return nil, false
	}
	if h := r.Header.Values(CatalogHeader); len(h) != 1 || h[0] != "music" {
		fail(w, 400, "music source requires music catalog header")
		return nil, true
	}
	if len(modes) != 1 || (modes[0] != "combined" && modes[0] != "local" && modes[0] != "remote") {
		fail(w, 400, "invalid music source")
		return nil, true
	}
	mode := modes[0]
	if mode == "remote" {
		return nil, false
	}
	if r.URL.Path == "/api/v1/search/suggestions" {
		if mode != "local" {
			return nil, false
		}
		q, ok := localQuery(r, "q", "region")
		if !ok {
			fail(w, 400, "invalid local suggestions request")
			return nil, true
		}
		if a.local == nil {
			fail(w, 404, "local music disabled")
			return nil, true
		}
		if status := a.localAllowed(r, subject); status != 0 {
			authFailure(w, status)
			return nil, true
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"query": q.Get("q"), "suggestions": []string{}})
		return nil, true
	}
	q, ok := localQuery(r, "q", "type", "page", "region")
	term := strings.TrimSpace(q.Get("q"))
	page := 1
	if p := q.Get("page"); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 1000 || strconv.Itoa(n) != p {
			ok = false
		} else {
			page = n
		}
	}
	if !ok || term == "" || len(term) > 200 || strings.IndexFunc(term, unicode.IsControl) >= 0 {
		if mode == "local" {
			fail(w, 400, "invalid or unsupported local search")
			return nil, true
		}
		return nil, false
	}
	typ := q.Get("type")
	songs := typ == "" || typ == "all" || typ == "video"
	entities := typ == "channel" || typ == "playlist"
	if mode == "combined" && ((!songs && !entities) || page != 1) {
		return nil, false
	}
	if a.local == nil {
		if mode == "local" {
			fail(w, 404, "local music disabled")
			return nil, true
		}
		return nil, false
	}
	if status := a.localAllowed(r, subject); status != 0 {
		if mode == "combined" && status == 403 {
			return nil, false
		}
		authFailure(w, status)
		return nil, true
	}
	if !songs && !entities {
		writeLocalSearch(w, []any{})
		return nil, true
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(w, 503, "local library busy")
		return nil, true
	}
	v, status := a.local.view()
	if status != 0 {
		if mode == "combined" {
			return nil, false
		}
		fail(w, status, "local library unavailable")
		return nil, true
	}
	var rows []any
	if songs {
		rows = v.searchTracks(term, page)
	} else {
		rows = v.searchEntities(term, typ, page)
	}
	if mode == "local" {
		writeLocalSearch(w, rows)
		return nil, true
	}
	return rows, false
}

type recordingKey struct {
	title, artist, album string
	duration             int
}

func recording(row map[string]any) recordingKey {
	m, _ := row["musicMetadata"].(map[string]any)
	title, _ := row["title"].(string)
	artist, _ := row["author"].(string)
	album, _ := m["album"].(string)
	// Catalog labels describe the recording, unlike uploader labels.
	if s, ok := m["title"].(string); ok && s != "" {
		title = s
	}
	if s, ok := m["artist"].(string); ok && s != "" {
		artist = s
	}
	d := 0
	switch n := row["lengthSeconds"].(type) {
	case int:
		d = n
	case float64:
		if n > 0 && n <= 86400 && n == float64(int(n)) {
			d = int(n)
		}
	}
	return recordingKey{searchText(title), strings.TrimSuffix(searchText(artist), " - topic"), searchText(album), d}
}
func sameRecording(a, b recordingKey) bool {
	return a.title != "" && a.artist != "" && a.album != "" && a.duration > 0 && b.duration > 0 && a.title == b.title && a.artist == b.artist && a.album == b.album && a.duration-b.duration <= 3 && b.duration-a.duration <= 3
}
func mergeLocalSearch(local, remote []any) []any {
	out := append(make([]any, 0, combinedSearchLimit), local...)
	keys := make([]recordingKey, 0, len(local))
	seen := map[string]bool{}
	for _, r := range local {
		if m, ok := r.(map[string]any); ok {
			keys = append(keys, recording(m))
			if id, ok := m["videoId"].(string); ok {
				seen[id] = true
			}
		}
	}
	for _, r := range remote {
		if len(out) >= combinedSearchLimit {
			break
		}
		if reservedSearchRow(r) {
			continue
		}
		if m, ok := r.(map[string]any); ok && m["type"] == "video" {
			id, _ := m["videoId"].(string)
			if seen[id] {
				continue
			}
			duplicate := false
			candidate := recording(m)
			for _, key := range keys {
				if sameRecording(key, candidate) {
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
			if id != "" {
				seen[id] = true
			}
		}
		out = append(out, r)
	}
	return out
}
