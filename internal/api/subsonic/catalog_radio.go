package subsonic

import (
	"context"
	"directfin/internal/library"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RadioTrack contains a playable local recording or a catalog track. The
// recommendation order is maintained; the underlying library is never changed.
type RadioTrack struct {
	Remote   RemoteTrack
	Local    *library.Track
	metadata catalogSong
}

func (t RadioTrack) RemoteSong() map[string]any { return t.metadata.video().song() }

// Resolve a local seed only when a unique catalog recording matches title,
// artist, album (when known) and duration. Never substitute a guessed video.
func (p *RemoteMusic) radioSeed(ctx context.Context, id string, m *library.Music) (string, string, error) {
	if raw, ok := remoteVideoID(id); ok {
		key := ""
		if hit, ok := p.catalog.lookup(raw); ok {
			key = remoteKey(hit.Title, hit.Artist)
		}
		return raw, key, nil
	}
	if m == nil || m.Tracks[id] == nil {
		return "", "", errors.New("unknown song seed")
	}
	t := m.Tracks[id]
	key := remoteKey(t.Title, t.Artist)
	query := strings.TrimSpace(t.Artist + " " + t.Title)
	if key == "" || t.Duration <= 0 || len(query) > 200 {
		return "", "", errors.New("unmatchable local song")
	}
	var response struct {
		Songs []catalogSong `json:"songs"`
	}
	if err := p.catalogRequest(ctx, "/v1/search", url.Values{"q": {query}, "limit": {"30"}}, &response, 4*time.Second); err != nil {
		return "", "", err
	}
	var match string
	for _, s := range response.Songs {
		if !s.valid() || remoteKey(s.Title, s.Artist) != key || s.Duration-t.Duration > 3 || t.Duration-s.Duration > 3 {
			continue
		}
		if t.Album != "" && normalizeMusicText(t.Album) != normalizeMusicText(s.Album) {
			continue
		}
		if match != "" && match != s.ID {
			return "", "", errors.New("ambiguous catalog seed")
		}
		match = s.ID
	}
	if match == "" {
		return "", "", errors.New("catalog seed not found")
	}
	return match, key, nil
}

// Radio returns one bounded, song-seeded recommendation batch. An explicit
// radio request may use the catalog in either search mode; it does not change
// regular fallback/combined search behavior. No persistent playlist or audio
// fetch is performed here. All playback goes through the existing stream path.
func (p *RemoteMusic) Radio(ctx context.Context, id string, m *library.Music, count int) ([]RadioTrack, error) {
	out := []RadioTrack{}
	if !p.HasCatalog() {
		return out, errors.New("catalog disabled")
	}
	count = max(0, min(count, remoteResultLimit))
	if count == 0 {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	raw, seedKey, err := p.radioSeed(ctx, id, m)
	if err != nil {
		return out, err
	}
	var response struct {
		Songs []catalogSong `json:"songs"`
	}
	if err := p.catalogRequest(ctx, "/v1/radio", url.Values{"id": {raw}, "limit": {strconv.Itoa(count)}}, &response, 9*time.Second); err != nil {
		return out, err
	}
	seenIDs := map[string]bool{raw: true}
	seenKeys := map[string]bool{}
	if seedKey != "" {
		seenKeys[seedKey] = true
	}
	used := map[string]bool{id: true}
	for _, s := range response.Songs {
		if !s.valid() || seenIDs[s.ID] {
			continue
		}
		key := remoteKey(s.Title, s.Artist)
		if key == "" || seenKeys[key] {
			continue
		}
		// Remember clean metadata and artwork for getSong and getCoverArt.
		p.catalog.remember(s)
		local := localAlbumMatch(m, s, 0, used)
		if local != nil {
			used[local.ID] = true
		}
		seenIDs[s.ID], seenKeys[key] = true, true
		out = append(out, RadioTrack{Remote: RemoteTrack{ID: remotePrefix + s.ID, Title: s.Title, Artist: s.Artist, Album: s.Album, Catalog: true}, Local: local, metadata: s})
		if len(out) >= count {
			break
		}
	}
	slog.Debug("remote music radio complete", "source", "ytmusicapi", "received", len(response.Songs), "accepted", len(out))
	return out, nil
}
