package subsonic

import (
	"context"
	"directfin/internal/library"
	"errors"
	"net/http"
	"strings"
)

var musicPunctuation = strings.NewReplacer("–", "-", "—", "-", "’", "'", "‘", "'")

func normalizeMusicText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(musicPunctuation.Replace(s))), " ")
}

func normalizedArtist(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(normalizeMusicText(s), " - topic"))
}

// Compare only known presentation labels and an artist prefix matching the
// actual author. Keep live, remix, cover, remaster and other version labels.
func remoteMatchKeys(title, artist string) []string {
	title, artist = normalizeMusicText(title), normalizedArtist(artist)
	var keys []string
	add := func(t string) {
		if k := remoteKey(t, artist); k != "" {
			for _, old := range keys {
				if old == k {
					return
				}
			}
			keys = append(keys, k)
		}
	}
	add(title)
	for _, label := range []string{" (official audio)", " [official audio]", " (official video)", " [official video]", " (official music video)", " [official music video]", " (lyric video)", " [lyric video]"} {
		if strings.HasSuffix(title, label) {
			title = strings.TrimSpace(strings.TrimSuffix(title, label))
			break
		}
	}
	add(title)
	if artist != "" && strings.HasPrefix(title, artist+" - ") {
		add(strings.TrimPrefix(title, artist+" - "))
	}
	return keys
}

func localMusicKeys(tracks []*library.Track) map[string]bool {
	keys := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		if t != nil {
			if k := remoteKey(t.Title, t.Artist); k != "" {
				keys[k] = true
			}
		}
	}
	return keys
}

// MusicTrackMatches allows an artist/title query to span local metadata fields.
// Used only when the optional remote provider is enabled.
func MusicTrackMatches(query string, t *library.Track) bool {
	if t == nil {
		return false
	}
	words := strings.Fields(normalizeMusicText(query))
	if len(words) == 0 {
		return false
	}
	hay := normalizeMusicText(strings.Join([]string{t.Title, t.Artist, t.Album, t.AlbumArtist}, " "))
	for _, word := range words {
		if !strings.Contains(hay, word) {
			return false
		}
	}
	return true
}

// RemoteTrack is the minimal public view needed by the built-in browser.
// No upstream playback URLs are returned.
type RemoteTrack struct {
	ID, Title, Artist, Album string
	Catalog                  bool
}

// SearchWeb respects the same provider mode, filters and duplicate rules as
// Subsonic. The browser paginates the combined list after appending remote hits.
func (p *RemoteMusic) SearchWeb(ctx context.Context, query string, local []*library.Track) []RemoteTrack {
	if !p.searchAllowed(len(local), 0, 0, remoteResultLimit) {
		return nil
	}
	hits := p.search(ctx, query, localMusicKeys(local))
	out := make([]RemoteTrack, 0, len(hits))
	for _, h := range hits {
		out = append(out, RemoteTrack{ID: h["id"].(string), Title: h["title"].(string), Artist: h["artist"].(string), Album: h["album"].(string), Catalog: h["catalogSource"] == "ytmusicapi"})
	}
	return out
}

// IsRemoteTrack matches only stable IDs, not paths or arbitrary URLs.
func IsRemoteTrack(id string) bool { _, ok := remoteVideoID(id); return ok }

// The caller must authenticate or validate its own signed grant first.
func (p *RemoteMusic) StreamTrack(w http.ResponseWriter, r *http.Request, id string) error {
	v, ok := remoteVideoID(id)
	if p == nil || !ok {
		return errors.New("remote track unavailable")
	}
	return p.stream(w, r, v)
}

func (p *RemoteMusic) CoverTrack(w http.ResponseWriter, r *http.Request, id string) error {
	v, ok := remoteVideoID(id)
	if p == nil || !ok {
		return errors.New("remote track unavailable")
	}
	return p.cover(w, r, v)
}
