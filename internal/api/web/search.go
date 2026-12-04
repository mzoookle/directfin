package web

import (
	"directfin/internal/library"
	"directfin/internal/streaming"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func musicArtistEntry(ar *library.Artist) entry {
	return entry{Name: ar.Name, Folder: true, Link: musicLink("artist", ar.ID), Kind: "Artist"}
}
func musicAlbumEntry(al *library.Album) entry {
	e := entry{Name: al.Name + " — " + al.Artist, Folder: true, Link: musicLink("album", al.ID), Kind: "Album"}
	if al.Cover != "" || al.PictureTrack != nil {
		e.Art = "/browse/music-art/" + al.ID
	}
	return e
}
func musicTrackEntry(m *library.Music, t *library.Track) entry {
	e := entry{Name: t.Title + " — " + t.Artist, Format: strings.ToUpper(strings.TrimPrefix(filepath.Ext(t.Path), ".")), MIME: streaming.MIME(t.Path), URL: "/browse/audio/" + t.ID, Size: t.Size, Audio: true, Kind: "Track"}
	if al := m.Albums[t.AlbumID]; al != nil && (al.Cover != "" || al.PictureTrack != nil) {
		e.Art = "/browse/music-art/" + al.ID
	}
	return e
}
func (a *Adapter) signAudioEntry(e *entry) {
	if e.Folder || !e.Audio {
		return
	}
	tid := strings.TrimPrefix(e.URL, "/browse/audio/")
	e.URL = a.audioURL(tid)
	if a.Cast {
		e.CastURL = a.CastBase + e.URL
		e.CastLink = "/browse/cast?" + url.Values{"track": {tid}}.Encode()
	}
}
func (a *Adapter) videoEntry(i *library.Item, f, art string) entry {
	sid := library.ID(f)
	grant := a.Credentials.StreamGrantFor("web", i.ID, sid, time.Now().Add(12*time.Hour))
	path := "/browse/media/" + i.ID + "/" + sid + "?grant=" + url.QueryEscape(grant)
	name := i.Name
	if len(i.Files) > 1 {
		name += " — " + filepath.Base(f)
	}
	return entry{Name: name, Format: strings.ToUpper(strings.TrimPrefix(filepath.Ext(f), ".")), MIME: streaming.MIME(f), URL: path, CastURL: a.CastBase + path, CastLink: "/browse/cast?" + url.Values{"item": {i.ID}, "source": {sid}}.Encode(), Size: i.Sizes[f], Art: art, Kind: i.Type}
}

// Search both published indexes independently, without opening media files.
// Generate signed URLs only for visible results, not for every match.
func (a *Adapter) searchPage(w http.ResponseWriter, r *http.Request, x *library.Index) {
	if x == nil || (x.Items == nil && (!a.Music || x.Music == nil)) {
		http.Error(w, "Library not ready", 503)
		return
	}
	q := r.URL.Query()
	search := strings.TrimSpace(q.Get("q"))
	scope := q.Get("scope")
	if scope != "video" && scope != "music" {
		scope = "all"
	}
	if !a.Music && scope == "music" {
		scope = "all"
	}
	needle := strings.ToLower(search)
	match := func(s string) bool { return strings.Contains(strings.ToLower(s), needle) }
	v := view{Title: "Search results", Search: search, SearchAction: "/browse/", Cast: a.Cast, CastBase: a.CastBase, Music: a.Music, Mixed: true}
	type result struct {
		e    entry
		item *library.Item
		file string
		key  string
	}
	var results []result
	add := func(e entry, key string) { results = append(results, result{e: e, key: key}) }
	if scope == "video" && x.Items == nil {
		v.Notice = "Video library is unavailable or still indexing."
	}
	if scope != "music" {
		for _, i := range x.Items {
			if i.Type == "CollectionFolder" || i.Type == "Season" || !match(i.Name+" "+i.Series) {
				continue
			}
			art := ""
			if i.Primary != "" {
				art = "/browse/art/" + i.ID
			}
			if len(i.Files) == 0 {
				add(entry{Name: i.Name, Link: "/browse/?parent=" + url.QueryEscape(i.ID), Folder: true, Art: art, Kind: i.Type}, "video:"+i.ID)
				continue
			}
			for _, f := range i.Files {
				name := i.Name
				if len(i.Files) > 1 {
					name += " — " + filepath.Base(f)
				}
				results = append(results, result{e: entry{Name: name, Art: art, Kind: i.Type}, item: i, file: f, key: "video:" + i.ID + ":" + library.ID(f)})
			}
		}
	}
	if a.Music && scope != "video" {
		if x.Music == nil {
			v.Notice = "Music is still indexing. Search again when it is ready."
		} else {
			m := x.Music
			for _, ar := range m.Artists {
				if match(ar.Name) {
					add(musicArtistEntry(ar), "artist:"+ar.ID)
				}
			}
			for _, al := range m.Albums {
				if match(al.Name + " " + al.Artist) {
					add(musicAlbumEntry(al), "album:"+al.ID)
				}
			}
			for _, t := range m.Tracks {
				if match(t.Title + " " + t.Artist + " " + t.Album + " " + t.AlbumArtist) {
					add(musicTrackEntry(m, t), "track:"+t.ID)
				}
			}
		}
	}
	sort.Slice(results, func(i, j int) bool {
		a, b := strings.ToLower(results[i].e.Name), strings.ToLower(results[j].e.Name)
		if a == b {
			return results[i].key < results[j].key
		}
		return a < b
	})
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(0, min(offset, len(results)))
	end := min(offset+60, len(results))
	link := func(s string, n int) string {
		return "/browse/?" + url.Values{"q": {search}, "scope": {s}, "offset": {strconv.Itoa(n)}}.Encode()
	}
	v.Scope = scope
	v.AllLink = link("all", 0)
	v.VideoLink = link("video", 0)
	v.MusicLink = link("music", 0)
	v.ResultCount = len(results)
	if offset > 0 {
		v.Prev = link(scope, max(0, offset-60))
	}
	if end < len(results) {
		v.Next = link(scope, end)
	}
	for _, hit := range results[offset:end] {
		e := hit.e
		if hit.item != nil {
			e = a.videoEntry(hit.item, hit.file, e.Art)
		} else {
			a.signAudioEntry(&e)
		}
		v.Entries = append(v.Entries, e)
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; media-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	a.decorateView(x, &v, "")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == "GET" {
		page.ExecuteTemplate(w, "page.html", v)
	}
}
