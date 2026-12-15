package invidious

import (
	"bytes"
	"context"
	"crypto/rand"
	"directfin/internal/invidiousaccount"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const privatePlaylistsRoot = "/api/v1/auth/playlists"

type PlaylistBackend interface {
	Playlists(context.Context, GrantSubject, invidiousaccount.PlaylistChange, bool) ([]invidiousaccount.Playlist, int)
}

func playlistRandomID() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}
func playlistJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	raw, err := io.ReadAll(r.Body)
	if err != nil || !utf8.Valid(raw) {
		return false
	}
	// encoding/json otherwise accepts duplicate fields (including case
	// variants) with last-value-wins semantics. Account mutations must have
	// one unambiguous interpretation. Current payloads are flat objects with
	// strings or arrays of strings; typed decoding still validates values.
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return false
	}
	keys := json.NewDecoder(bytes.NewReader(raw))
	first, err := keys.Token()
	if err != nil || first != json.Delim('{') {
		return false
	}
	seen := make([]string, 0, 2)
	for keys.More() {
		key, err := keys.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return false
		}
		// Match encoding/json's Unicode case-folding rules, not just ASCII
		// lowercase. Typed decoding has already rejected unknown keys.
		for _, previous := range seen {
			if strings.EqualFold(previous, name) {
				return false
			}
		}
		seen = append(seen, name)
		var value json.RawMessage
		if keys.Decode(&value) != nil {
			return false
		}
	}
	if end, err := keys.Token(); err != nil || end != json.Delim('}') {
		return false
	}
	return true
}
func playlistRow(p invidiousaccount.Playlist, page int) map[string]any {
	start, end := 0, len(p.Entries)
	if page > 0 {
		start = min((page-1)*invidiousaccount.PlaylistPageSize, end)
		end = min(start+invidiousaccount.PlaylistPageSize, end)
	}
	videos := make([]any, 0, end-start)
	for i, e := range p.Entries[start:end] {
		art := "/vi/" + e.VideoID + "/mqdefault.jpg"
		if invidiousaccount.LocalVideo(e.VideoID) {
			art = localArtPrefix + e.VideoID
		}
		row := map[string]any{"type": "video", "videoId": e.VideoID, "title": e.Title, "author": e.Author, "lengthSeconds": e.Duration, "index": start + i, "indexId": e.ID, "isListed": e.Listed, "videoThumbnails": localImages(art)}
		if e.AuthorID != "" {
			row["authorId"] = e.AuthorID
			row["authorUrl"] = "/channel/" + e.AuthorID
		}
		videos = append(videos, row)
	}
	return map[string]any{"type": "invidiousPlaylist", "playlistId": p.ID, "title": p.Title, "author": "Directfin", "videoCount": len(p.Entries), "updated": p.Updated, "privacy": "private", "isListed": false, "videos": videos}
}
func playlistFailure(w http.ResponseWriter, status int) {
	switch status {
	case 400, 404, 409, 502:
		fail(w, status, "playlist operation unavailable")
	default:
		authFailure(w, status)
	}
}
func (a *Adapter) servePrivatePlaylists(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values, b PlaylistBackend) {
	c := invidiousaccount.PlaylistChange{}
	path := r.URL.Path
	if path == privatePlaylistsRoot {
		switch r.Method {
		case http.MethodGet:
			c.Op = "list"
		case http.MethodPost:
			c.Op = "create"
		default:
			fail(w, 405, "method not allowed")
			return
		}
	} else {
		parts := strings.Split(strings.TrimPrefix(path, privatePlaylistsRoot+"/"), "/")
		c.ID = parts[0]
		if !invidiousaccount.ValidPlaylistID(c.ID) {
			fail(w, 404, "playlist unavailable")
			return
		}
		switch {
		case len(parts) == 1 && r.Method == http.MethodGet:
			c.Op = "get"
		case len(parts) == 1 && r.Method == http.MethodPatch:
			c.Op = "rename"
		case len(parts) == 2 && parts[1] == "videos" && r.Method == http.MethodPut:
			c.Op = "reorder"
		case len(parts) == 1 && r.Method == http.MethodDelete:
			c.Op = "delete"
		case len(parts) == 2 && parts[1] == "videos" && r.Method == http.MethodPost:
			c.Op = "add"
		case len(parts) == 3 && parts[1] == "videos" && r.Method == http.MethodDelete && invidiousaccount.ValidEntryID(parts[2]):
			c.Op = "remove"
			c.EntryID = parts[2]
		default:
			fail(w, 405, "method not allowed")
			return
		}
	}
	// Preserve full unpaginated responses for older clients. Explicit pages
	// contain at most PlaylistPageSize entries with absolute visible indices.
	page := 0
	for key := range q {
		switch key {
		case "local":
			if q.Get(key) != "true" {
				fail(w, 400, "invalid playlist query")
				return
			}
		case "page":
			var err error
			page, err = strconv.Atoi(q.Get(key))
			if c.Op != "get" || err != nil || page < 1 || page > 10000 {
				fail(w, 400, "invalid playlist page")
				return
			}
		case "remote_only":
			if q.Get(key) != "true" || (c.Op != "delete" && c.Op != "reorder") {
				fail(w, 400, "invalid playlist query")
				return
			}
			c.RemoteOnly = true
		default:
			fail(w, 400, "invalid playlist query")
			return
		}
	}
	if c.Op != "create" && c.Op != "add" && c.Op != "rename" && c.Op != "reorder" && r.ContentLength != 0 {
		fail(w, 400, "unexpected request body")
		return
	}
	if c.Op == "create" {
		var body struct {
			Title   string `json:"title"`
			Privacy string `json:"privacy"`
		}
		if !playlistJSON(w, r, &body, 2048) || !invidiousaccount.ValidName(strings.TrimSpace(body.Title)) || body.Privacy != "private" {
			fail(w, 400, "only private playlists are supported")
			return
		}
		id, err := playlistRandomID()
		if err != nil {
			fail(w, 503, "playlist unavailable")
			return
		}
		c.ID = "IVPLdf" + id
		c.Title = strings.TrimSpace(body.Title)
		c.Updated = time.Now().Unix()
	}
	if c.Op == "add" {
		var body struct {
			VideoID string `json:"videoId"`
		}
		if !playlistJSON(w, r, &body, 2048) || !invidiousaccount.ValidVideoID(body.VideoID) {
			fail(w, 400, "invalid video identifier")
			return
		}
		// Verify ownership before contacting the remote metadata provider. Storage
		// will revalidate ownership and credential state again for the mutation.
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		_, status := b.Playlists(ctx, subject, invidiousaccount.PlaylistChange{Op: "get", ID: c.ID}, a.local != nil)
		cancel()
		if status != 0 {
			playlistFailure(w, status)
			return
		}
		entry, status := a.playlistEntry(r, subject, body.VideoID)
		if status != 0 {
			playlistFailure(w, status)
			return
		}
		c.Entry = entry
		c.Updated = time.Now().Unix()
	}
	if c.Op == "rename" {
		var body struct {
			Title string `json:"title"`
		}
		if !playlistJSON(w, r, &body, 2048) || !invidiousaccount.ValidName(strings.TrimSpace(body.Title)) {
			fail(w, 400, "invalid playlist title")
			return
		}
		c.Title = strings.TrimSpace(body.Title)
		c.Updated = time.Now().Unix()
	}
	if c.Op == "reorder" {
		var body struct {
			Expected []string `json:"expectedIndexIds"`
			Order    []string `json:"indexIds"`
		}
		if !playlistJSON(w, r, &body, 40<<10) {
			fail(w, 400, "invalid playlist order")
			return
		}
		c.ExpectedOrder, c.Order = body.Expected, body.Order
		c.Updated = time.Now().Unix()
		if !c.Valid() {
			fail(w, 400, "invalid playlist order")
			return
		}
	}
	if c.Op == "remove" {
		c.Updated = time.Now().Unix()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, status := b.Playlists(ctx, subject, c, a.local != nil)
	if status != 0 {
		playlistFailure(w, status)
		return
	}
	if c.Op == "delete" || c.Op == "remove" {
		w.WriteHeader(204)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if c.Op == "list" {
		out := make([]any, 0, len(rows))
		for _, p := range rows {
			out = append(out, playlistRow(p, 0))
		}
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if len(rows) != 1 {
		fail(w, 503, "playlist unavailable")
		return
	}
	if c.Op == "create" {
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]string{"playlistId": rows[0].ID})
		return
	}
	if c.Op == "add" {
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]string{"indexId": c.Entry.ID, "videoId": c.Entry.VideoID})
		return
	}
	row := playlistRow(rows[0], page)
	_ = json.NewEncoder(w).Encode(row)
}
func (a *Adapter) playlistEntry(r *http.Request, subject GrantSubject, id string) (e invidiousaccount.Entry, status int) {
	e.ID, _ = playlistRandomID()
	e.VideoID = id
	if e.ID == "" {
		return e, 503
	}
	if invidiousaccount.LocalVideo(id) {
		if a.local == nil {
			return e, 404
		}
		if status = a.localAllowed(r, subject); status != 0 {
			return e, status
		}
		v, s := a.local.view()
		if s != 0 {
			return e, s
		}
		t := v.music.Tracks[v.tracks[id]]
		if !v.playable(t) {
			return e, 404
		}
		e.Title = strings.TrimSpace(t.Title)
		e.Author = strings.TrimSpace(t.Artist)
		e.Duration = t.Duration
		row := v.trackRow(t)
		e.AuthorID, _ = row["authorId"].(string)
	} else {
		select {
		case a.slots <- struct{}{}:
			defer func() { <-a.slots }()
		default:
			return e, 503
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		target := *a.origin
		target.Path = "/api/v1/videos/" + id
		target.RawQuery = "fields=videoId,title,author,authorId,lengthSeconds,isListed,paid,premium,isPrivate,isUnlisted,membersOnly,isMembersOnly,visibility,privacy,liveNow,isUpcoming"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return e, 502
		}
		req.Header.Set("Accept", "application/json")
		res, err := a.client.Do(req)
		if err != nil {
			return e, 502
		}
		defer res.Body.Close()
		if res.StatusCode == 404 || res.StatusCode == 410 {
			return e, 404
		}
		if res.StatusCode == 429 {
			return e, 429
		}
		if res.StatusCode != 200 {
			return e, 502
		}
		mt, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" {
			return e, 502
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, (64<<10)+1))
		if err != nil || len(raw) > 64<<10 {
			return e, 502
		}
		var v struct {
			VideoID       string  `json:"videoId"`
			Title         string  `json:"title"`
			Author        string  `json:"author"`
			AuthorID      string  `json:"authorId"`
			Duration      int     `json:"lengthSeconds"`
			Listed        *bool   `json:"isListed"`
			Paid          bool    `json:"paid"`
			Premium       bool    `json:"premium"`
			Private       bool    `json:"isPrivate"`
			Unlisted      bool    `json:"isUnlisted"`
			MembersOnly   bool    `json:"membersOnly"`
			IsMembersOnly bool    `json:"isMembersOnly"`
			Visibility    *string `json:"visibility"`
			Privacy       *string `json:"privacy"`
			Live          bool    `json:"liveNow"`
			Upcoming      bool    `json:"isUpcoming"`
		}
		if json.Unmarshal(raw, &v) != nil || v.VideoID != id || v.Listed == nil || !*v.Listed || v.Paid || v.Premium || v.Private || v.Unlisted || v.MembersOnly || v.IsMembersOnly || v.Live || v.Upcoming || !feedPublic(v.Visibility) || !feedPublic(v.Privacy) || !invidiousaccount.ValidChannel(v.AuthorID) || invidiousaccount.LocalArtist(v.AuthorID) {
			return e, 404
		}
		e.Title = strings.TrimSpace(v.Title)
		e.Author = strings.TrimSpace(v.Author)
		e.AuthorID = v.AuthorID
		e.Duration = v.Duration
		e.Listed = true
	}
	if !e.Valid() {
		return e, 400
	}
	return e, 0
}
