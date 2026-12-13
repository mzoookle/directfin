package invidious

import (
	"crypto/sha256"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Separate, versioned synthetic namespaces. The album prefix is reserved on
// this adapter; these IDs are not genuine YouTube links.
var localArtistPattern = regexp.MustCompile(`^UCdf[A-Za-z0-9_-]{19}B$`)
var localAlbumPattern = regexp.MustCompile(`^OLAK5uy_DFLOCAL_[A-Za-z0-9_-]{22}$`)

const localArtPrefix = "/ggpht/dflocal_"
const localPageSize = 100

func LocalArtistID(id string) string {
	h := sha256.Sum256([]byte("directfin-local-artist-v1\x00" + id))
	return "UCdf" + base64.RawURLEncoding.EncodeToString(h[:15])[:19] + "B"
}
func LocalAlbumID(id string) string {
	h := sha256.Sum256([]byte("directfin-local-album-v1\x00" + id))
	return "OLAK5uy_DFLOCAL_" + base64.RawURLEncoding.EncodeToString(h[:16])
}
func entityIDs[T any](items map[string]T, alias func(string) string, original func(T) string) map[string]string {
	out := make(map[string]string, len(items))
	for id, t := range items {
		if id == "" || original(t) != id {
			continue
		}
		k := alias(id)
		if _, ok := out[k]; ok {
			out[k] = ""
		} else {
			out[k] = id
		}
	}
	return out
}

type localView struct {
	music                   *library.Music
	tracks, artists, albums map[string]string
}

func (v *localView) playable(t *library.Track) bool {
	if t == nil || t.ID == "" || v.tracks[LocalTrackID(t.ID)] != t.ID || v.music.Tracks[t.ID] != t || t.Size <= 0 || t.Duration <= 0 || strings.TrimSpace(t.Title) == "" {
		return false
	}
	typ, _ := localAudioFormat(t.Path)
	return typ != ""
}
func (v *localView) album(id string) *library.Album {
	if original := v.albums[id]; original != "" {
		return v.music.Albums[original]
	}
	return nil
}
func (v *localView) artist(id string) *library.Artist {
	if original := v.artists[id]; original != "" {
		return v.music.Artists[original]
	}
	return nil
}
func (v *localView) albumTracks(al *library.Album) []*library.Track {
	rows := make([]*library.Track, 0, len(al.Tracks))
	seen := map[string]bool{}
	for _, t := range al.Tracks {
		if v.playable(t) && t.AlbumID == al.ID && !seen[t.ID] {
			rows = append(rows, t)
			seen[t.ID] = true
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Disc != b.Disc {
			return a.Disc < b.Disc
		}
		if a.Number != b.Number {
			return a.Number < b.Number
		}
		return a.ID < b.ID
	})
	return rows
}
func (v *localView) artistAlbums(ar *library.Artist) []*library.Album {
	rows := make([]*library.Album, 0, len(ar.Albums))
	seen := map[string]bool{}
	for _, al := range ar.Albums {
		if al != nil && al.ID != "" && v.album(LocalAlbumID(al.ID)) == al && al.ArtistID == ar.ID && !seen[al.ID] {
			rows = append(rows, al)
			seen[al.ID] = true
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Year != b.Year {
			return a.Year < b.Year
		}
		return a.ID < b.ID
	})
	return rows
}
func (v *localView) albumArt(al *library.Album) bool {
	return al != nil && (al.Cover != "" || (al.PictureTrack != nil && v.music.Tracks[al.PictureTrack.ID] == al.PictureTrack && al.PictureTrack.AlbumID == al.ID && al.PictureTrack.Picture.Length > 0))
}
func (v *localView) trackArt(t *library.Track) string {
	if t.Cover != "" || t.Picture.Length > 0 {
		return localArtPrefix + LocalTrackID(t.ID)
	}
	if al := v.album(LocalAlbumID(t.AlbumID)); v.albumArt(al) {
		return localArtPrefix + LocalAlbumID(al.ID)
	}
	return ""
}
func localImages(path string) []any {
	if path == "" {
		return []any{}
	}
	return []any{map[string]any{"url": path, "width": 0, "height": 0}}
}
func (v *localView) trackRow(t *library.Track) map[string]any {
	art := localImages(v.trackArt(t))
	music := map[string]any{"title": t.Title, "artist": t.Artist, "album": t.Album, "thumbnails": art}
	row := map[string]any{"type": "video", "videoId": LocalTrackID(t.ID), "title": t.Title, "author": t.Artist, "lengthSeconds": t.Duration, "isListed": false, "liveNow": false, "isUpcoming": false, "genre": "Music", "description": "Local music · Directfin", "videoThumbnails": art, "musicMetadata": music}
	if al := v.album(LocalAlbumID(t.AlbumID)); al != nil {
		music["albumPlaylistId"] = LocalAlbumID(al.ID)
	}
	// The indexed artist represents the album artist. Do not link a different
	// credited performer to that ID on compilation tracks.
	if ar := v.artist(LocalArtistID(t.ArtistID)); ar != nil && strings.EqualFold(strings.TrimSpace(ar.Name), strings.TrimSpace(t.Artist)) {
		id := LocalArtistID(ar.ID)
		row["authorId"] = id
		row["authorUrl"] = "/channel/" + id
		music["artistCredits"] = []any{map[string]any{"name": t.Artist, "id": id}}
	}
	return row
}
func (v *localView) albumRow(al *library.Album, count int) map[string]any {
	row := map[string]any{"type": "playlist", "playlistId": LocalAlbumID(al.ID), "title": al.Name, "author": al.Artist, "videoCount": count, "isListed": false, "videos": []any{}}
	if ar := v.artist(LocalArtistID(al.ArtistID)); ar != nil {
		id := LocalArtistID(ar.ID)
		row["authorId"] = id
		row["authordId"] = id
		row["authorUrl"] = "/channel/" + id
	}
	if v.albumArt(al) {
		row["playlistThumbnail"] = localArtPrefix + LocalAlbumID(al.ID)
	}
	return row
}
func (v *localView) artistRow(ar *library.Artist) map[string]any {
	id := LocalArtistID(ar.ID)
	return map[string]any{"type": "channel", "author": ar.Name, "authorId": id, "authorUrl": "/channel/" + id, "authorThumbnails": []any{}, "subCount": 0, "autoGenerated": false, "description": "Local music · Directfin", "latestVideos": []any{}, "tabs": []any{"releases", "videos"}, "isListed": false}
}
func localPage(q url.Values, key string) (int, bool) {
	raw := q.Get(key)
	if raw == "" {
		return 0, true
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > 100000 || strconv.Itoa(n) != raw {
		return 0, false
	}
	if key == "page" {
		n--
	}
	return n * localPageSize, true
}
func localQuery(r *http.Request, keys ...string) (url.Values, bool) {
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		return nil, false
	}
	for k, vs := range q {
		if len(vs) != 1 {
			return nil, false
		}
		found := false
		for _, x := range keys {
			if k == x {
				found = true
			}
		}
		if !found {
			return nil, false
		}
	}
	return q, true
}

// Route all reserved IDs locally, including unsupported routes and disabled
// mode, so a synthetic identifier is never submitted to the remote provider.
func (a *Adapter) serveLocalRoute(w http.ResponseWriter, r *http.Request, subject GrantSubject) bool {
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	art := strings.HasPrefix(r.URL.Path, localArtPrefix)
	reserved := art
	for _, s := range p {
		if localTrackPattern.MatchString(s) || localArtistPattern.MatchString(s) || localAlbumPattern.MatchString(strings.TrimPrefix(s, "VL")) {
			reserved = true
		}
	}
	if !reserved {
		return false
	}
	if a.local == nil {
		fail(w, 404, "local music disabled")
		return true
	}
	if len(p) == 4 && p[0] == "api" && p[1] == "v1" && p[2] == "videos" && localTrackPattern.MatchString(p[3]) {
		a.serveLocalMetadata(w, r, subject, p[3])
		return true
	}
	if status := a.localAllowed(r, subject); status != 0 {
		authFailure(w, status)
		return true
	}
	v, status := a.local.view()
	if status != 0 {
		fail(w, status, "local library unavailable")
		return true
	}
	// Bound simultaneous local metadata and image work without holding the lock.
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(w, 503, "local library busy")
		return true
	}
	if art {
		a.serveLocalArt(w, r, v, strings.TrimPrefix(r.URL.Path, localArtPrefix))
		return true
	}
	if len(p) < 4 || p[0] != "api" || p[1] != "v1" {
		fail(w, 404, "unsupported local route")
		return true
	}
	var row map[string]any
	switch {
	case len(p) == 4 && p[2] == "playlists" && localAlbumPattern.MatchString(p[3]):
		q, ok := localQuery(r, "page", "fields")
		off, valid := localPage(q, "page")
		if !ok || !valid {
			fail(w, 400, "invalid album request")
			return true
		}
		al := v.album(p[3])
		if al == nil {
			break
		}
		tracks := v.albumTracks(al)
		row = v.albumRow(al, len(tracks))
		row["type"] = "youtubePlayList"
		rows := []any{}
		for i := min(off, len(tracks)); i < min(off+localPageSize, len(tracks)); i++ {
			t := v.trackRow(tracks[i])
			t["index"] = i
			rows = append(rows, t)
		}
		row["videos"] = rows
	case p[2] == "channels" && localArtistPattern.MatchString(p[3]):
		ar := v.artist(p[3])
		if ar == nil {
			break
		}
		if len(p) == 4 {
			if _, ok := localQuery(r, "fields"); !ok {
				fail(w, 400, "invalid artist request")
				return true
			}
			row = v.artistRow(ar)
			break
		}
		if len(p) != 5 {
			break
		}
		q, ok := localQuery(r, "continuation", "sort_by", "sort", "fields")
		off, valid := localPage(q, "continuation")
		if !ok || !valid {
			fail(w, 400, "invalid artist page")
			return true
		}
		albums := v.artistAlbums(ar)
		switch p[4] {
		case "releases", "playlists":
			rows := []any{}
			for i := min(off, len(albums)); i < min(off+localPageSize, len(albums)); i++ {
				al := albums[i]
				rows = append(rows, v.albumRow(al, len(v.albumTracks(al))))
			}
			// Optional first-page remote suggestions; keep local IDs, visibility,
			// ordering and pagination unchanged. Never run for local-only mode.
			if p[4] == "releases" && off == 0 && combinedReleases(r) && a.catalog != nil {
				rows = append(rows, a.catalog.relatedLocalReleases(r.Context(), v, ar, localPageSize-len(rows))...)
				if status := a.localAllowed(r, subject); status != 0 {
					authFailure(w, status)
					return true
				}
			}
			row = map[string]any{"playlists": rows}
			if off+localPageSize < len(albums) {
				row["continuation"] = strconv.Itoa(off/localPageSize + 1)
			}
		case "videos":
			// Page over the sorted album/track sequence without materializing every row.
			rows := []any{}
			pos := 0
			more := false
			for _, al := range albums {
				for _, t := range v.albumTracks(al) {
					if pos >= off+localPageSize {
						more = true
						break
					}
					if pos >= off {
						rows = append(rows, v.trackRow(t))
					}
					pos++
				}
				if more {
					break
				}
			}
			row = map[string]any{"videos": rows}
			if more {
				row["continuation"] = strconv.Itoa(off/localPageSize + 1)
			}
		}
	}
	if row == nil {
		fail(w, 404, "local resource unavailable")
		return true
	}
	body, e := json.Marshal(row)
	if e != nil || len(body) > maxBody {
		fail(w, 503, "local metadata unavailable")
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
	return true
}
func (a *Adapter) serveLocalArt(w http.ResponseWriter, r *http.Request, v *localView, id string) {
	if r.URL.RawQuery != "" {
		fail(w, 400, "invalid artwork request")
		return
	}
	var cover string
	var pic *library.Track
	if localTrackPattern.MatchString(id) {
		if t := v.music.Tracks[v.tracks[id]]; v.playable(t) {
			cover = t.Cover
			if t.Picture.Length > 0 {
				pic = t
			}
			if cover == "" && pic == nil {
				if al := v.album(LocalAlbumID(t.AlbumID)); v.albumArt(al) {
					cover = al.Cover
					pic = al.PictureTrack
				}
			}
		}
	} else if localAlbumPattern.MatchString(id) {
		if al := v.album(id); v.albumArt(al) {
			cover = al.Cover
			if al.PictureTrack != nil && al.PictureTrack.AlbumID == al.ID {
				pic = al.PictureTrack
			}
		}
	}
	if cover != "" {
		f, e := streaming.OpenRegular(cover)
		if e == nil {
			defer f.Close()
			b, e := io.ReadAll(io.LimitReader(f, maxBody+1))
			if e == nil && len(b) <= maxBody {
				typ := http.DetectContentType(b)
				if typ == "image/jpeg" || typ == "image/png" || typ == "image/webp" {
					w.Header().Set("Content-Type", typ)
					_, _ = w.Write(b)
					return
				}
			}
		}
	}
	if pic != nil && v.music.Tracks[pic.ID] == pic && pic.Picture.Length > 0 && pic.Picture.Length <= maxBody {
		streaming.ServePicture(w, r, pic)
		return
	}
	fail(w, 404, "local artwork unavailable")
}
