package web

import (
	"directfin/internal/library"
	"directfin/internal/streaming"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func musicLink(kind, id string) string {
	return "/browse/music?" + url.Values{"kind": {kind}, "id": {id}}.Encode()
}
func (a *Adapter) musicPage(w http.ResponseWriter, r *http.Request) {
	x := a.Store.Load()
	if x == nil || x.Music == nil {
		http.Error(w, "Music library not ready", 503)
		return
	}
	m := x.Music
	if strings.HasPrefix(r.URL.Path, "/browse/music-art/") {
		id := strings.TrimPrefix(r.URL.Path, "/browse/music-art/")
		al := m.Albums[id]
		if al == nil {
			http.NotFound(w, r)
			return
		}
		if al.Cover != "" {
			streaming.Serve(w, r, al.Cover)
		} else if al.PictureTrack != nil {
			streaming.ServePicture(w, r, al.PictureTrack)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; media-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	q := r.URL.Query()
	kind, id, search := q.Get("kind"), q.Get("id"), strings.TrimSpace(q.Get("q"))
	v := view{Title: "Music", Music: true, Audio: true, Cast: a.Cast, CastBase: a.CastBase, Search: search, SearchAction: "/browse/music"}
	var entries []entry
	artist := musicArtistEntry
	album := musicAlbumEntry
	track := func(t *library.Track) entry { return musicTrackEntry(m, t) }
	match := func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(search)) }
	if search != "" {
		v.Title = "Music search"
		for _, ar := range m.Artists {
			if match(ar.Name) {
				entries = append(entries, artist(ar))
			}
		}
		for _, al := range m.Albums {
			if match(al.Name + " " + al.Artist) {
				entries = append(entries, album(al))
			}
		}
		for _, t := range m.Tracks {
			if match(t.Title + " " + t.Artist + " " + t.Album) {
				entries = append(entries, track(t))
			}
		}
	} else {
		switch kind {
		case "":
			entries = []entry{{Name: "Artists", Icon: "artists", Folder: true, Link: musicLink("artists", "")}, {Name: "Albums", Icon: "album", Folder: true, Link: musicLink("albums", "")}, {Name: "Tracks", Icon: "music", Folder: true, Link: musicLink("tracks", "")}}
		case "artists":
			v.Title = "Artists"
			for _, ar := range m.Artists {
				entries = append(entries, artist(ar))
			}
		case "albums":
			v.Title = "Albums"
			for _, al := range m.Albums {
				entries = append(entries, album(al))
			}
		case "tracks":
			v.Title = "Tracks"
			for _, t := range m.Tracks {
				entries = append(entries, track(t))
			}
		case "artist":
			ar := m.Artists[id]
			if ar == nil {
				http.NotFound(w, r)
				return
			}
			v.Title = ar.Name
			v.ParentLink = musicLink("artists", "")
			for _, al := range ar.Albums {
				entries = append(entries, album(al))
			}
		case "album":
			al := m.Albums[id]
			if al == nil {
				http.NotFound(w, r)
				return
			}
			v.Title = al.Name
			v.ParentLink = musicLink("artist", al.ArtistID)
			ts := append([]*library.Track(nil), al.Tracks...)
			sort.Slice(ts, func(i, j int) bool {
				if ts[i].Disc != ts[j].Disc {
					return ts[i].Disc < ts[j].Disc
				}
				if ts[i].Number != ts[j].Number {
					return ts[i].Number < ts[j].Number
				}
				return ts[i].ID < ts[j].ID
			})
			for _, t := range ts {
				entries = append(entries, track(t))
			}
		default:
			http.NotFound(w, r)
			return
		}
	}
	if kind != "album" || search != "" {
		sort.Slice(entries, func(i, j int) bool {
			a, b := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
			if a == b {
				return entries[i].Link+entries[i].URL < entries[j].Link+entries[j].URL
			}
			return a < b
		})
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(0, min(offset, len(entries)))
	end := min(offset+60, len(entries))
	link := func(n int) string {
		return "/browse/music?" + url.Values{"kind": {kind}, "id": {id}, "q": {search}, "offset": {strconv.Itoa(n)}}.Encode()
	}
	if offset > 0 {
		v.Prev = link(max(0, offset-60))
	}
	if end < len(entries) {
		v.Next = link(end)
	}
	v.Entries = entries[offset:end]
	for i := range v.Entries {
		e := &v.Entries[i]
		a.signAudioEntry(e)
	}
	v.MusicHome = kind == "" && search == ""
	a.decorateView(x, &v, "")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == "GET" {
		page.ExecuteTemplate(w, "page.html", v)
	}
}
func (a *Adapter) audioURL(id string) string {
	return "/browse/audio/" + id + "?grant=" + url.QueryEscape(a.Credentials.StreamGrantFor("web-audio", id, id, time.Now().Add(12*time.Hour)))
}
func (a *Adapter) audio(w http.ResponseWriter, r *http.Request) {
	if a.Cast {
		mediaCORS(w)
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
	}
	slog.Debug("web audio request started", "method", r.Method, "range_present", r.Header.Get("Range") != "", "origin_present", r.Header.Get("Origin") != "", "grant_present", r.URL.Query().Get("grant") != "")
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/browse/audio/")
	if !a.Credentials.ValidStreamGrantFor("web-audio", r.URL.Query().Get("grant"), id, id, time.Now()) {
		http.Error(w, "Unauthorized", 401)
		return
	}
	x := a.Store.Load()
	if x == nil || x.Music == nil {
		http.Error(w, "Not ready", 503)
		return
	}
	t := x.Music.Tracks[id]
	if t == nil {
		http.NotFound(w, r)
		return
	}
	streaming.Serve(w, r, t.Path)
}

func (a *Adapter) castArt(w http.ResponseWriter, r *http.Request) {
	mediaCORS(w)
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/browse/cast-art/")
	if !a.Credentials.ValidStreamGrantFor("web-audio-art", r.URL.Query().Get("grant"), id, id, time.Now()) {
		http.Error(w, "Unauthorized", 401)
		return
	}
	x := a.Store.Load()
	if x == nil || x.Music == nil {
		http.Error(w, "Not ready", 503)
		return
	}
	al := x.Music.Albums[id]
	if al == nil {
		http.NotFound(w, r)
		return
	}
	if al.Cover != "" {
		streaming.Serve(w, r, al.Cover)
	} else if al.PictureTrack != nil {
		streaming.ServePicture(w, r, al.PictureTrack)
	} else {
		http.NotFound(w, r)
	}
}
