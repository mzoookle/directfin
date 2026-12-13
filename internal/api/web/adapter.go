// Package web implements a minimal authenticated local-media browser and Cast sender.
package web

import (
	"crypto/sha256"
	"directfin/internal/api/subsonic"
	"directfin/internal/auth"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"embed"
	"encoding/base64"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed page.html cast.html sender.js browse.js style.css logo.svg favicon.svg
var assets embed.FS
var page = template.Must(template.ParseFS(assets, "page.html", "cast.html"))
var senderSource, _ = assets.ReadFile("sender.js")

type Adapter struct {
	Store       *library.Store
	Credentials auth.Credentials
	Limiter     *auth.Limiter
	Music       bool
	Youtube     bool
	Remote      *subsonic.RemoteMusic
	Cast        bool
	CastBase    string
	// Set only on a request-local adapter after cookie authentication.
	sessionUser  string
	accountCSRF  string
	accountAdmin bool
}
type entry struct {
	RadioLink string
	Name, Link, Format, MIME, URL, CastURL, CastLink string
	Folder, Audio                                    bool
	Size                                             int64
	Art, Icon, Kind, Detail                          string
	Disabled                                         bool
	Remote                                           bool
}
type view struct {
	RemoteMusic bool
	Youtube     bool
	AccountUser string
	AccountCSRF string
	AccountAdmin bool
	QueueRadio bool
	QueueAlbum bool
	Title, Search, Parent, Prev, Next, CastBase string
	Entries                                     []entry
	Cast, Music, Audio, Mixed                   bool
	Notice                                      string
	Scope, AllLink, VideoLink, MusicLink        string
	ResultCount                                 int
	SearchAction, ParentLink                    string
	MoviesLink, TVLink, Active                  string
	Home, MusicHome                             bool
}

func (a *Adapter) login(w http.ResponseWriter, r *http.Request) bool {
	if a.sessionUser != "" {
		return true
	}
	u, p, ok := r.BasicAuth()
	if ok && u == a.Credentials.Username && a.Credentials.ValidPassword(p) {
		return true
	}
	if ok && a.Limiter != nil && !a.Limiter.Allow() {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Too many attempts", 429)
		return false
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="Directfin", charset="UTF-8"`)
	http.Error(w, "Authentication required", 401)
	return false
}
func (a *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if a.accountCSRF != "" {
		// Preserve the Origin header on same-origin form POSTs.
		w.Header().Set("Referrer-Policy", "same-origin")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if strings.HasPrefix(r.URL.Path, "/browse/cast-art/") && a.Music && a.Cast {
		a.castArt(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/browse/audio/") && a.Music {
		a.audio(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/browse/media/") {
		a.media(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.URL.Path == "/browse/style.css" || r.URL.Path == "/browse/sender.js" || r.URL.Path == "/browse/browse.js" || r.URL.Path == "/browse/logo.svg" || r.URL.Path == "/browse/favicon.svg" {
		if r.URL.Path == "/browse/sender.js" && !a.Cast {
			http.NotFound(w, r)
			return
		}
		name := filepath.Base(r.URL.Path)
		b, _ := assets.ReadFile(name)
		if strings.HasSuffix(name, ".js") {
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		} else if strings.HasSuffix(name, ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		} else {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		if r.Method == "GET" {
			w.Write(b)
		}
		return
	}
	if a.Music && (r.URL.Path == "/browse/music" || strings.HasPrefix(r.URL.Path, "/browse/music-art/")) {
		if a.login(w, r) {
			a.musicPage(w, r)
		}
		return
	}
	if r.URL.Path != "/browse" && r.URL.Path != "/browse/" && r.URL.Path != "/browse/cast" && !strings.HasPrefix(r.URL.Path, "/browse/art/") {
		http.NotFound(w, r)
		return
	}
	if !a.login(w, r) {
		return
	}
	x := a.Store.Load()
	if r.URL.Path == "/browse/cast" {
		a.castPage(w, r, x)
		return
	}
	if (r.URL.Path == "/browse" || r.URL.Path == "/browse/") && strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		a.searchPage(w, r, x)
		return
	}
	if x == nil || x.Items == nil {
		// The home page remains usable while video initializes, including music-only mode.
		if (r.URL.Path == "/browse" || r.URL.Path == "/browse/") && r.URL.Query().Get("parent") == "" && r.URL.Query().Get("q") == "" && a.Music {
			x = &library.Index{}
		} else {
			http.Error(w, "Not ready", 503)
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, "/browse/art/") {
		i := x.Items[strings.TrimPrefix(r.URL.Path, "/browse/art/")]
		if i == nil {
			http.NotFound(w, r)
			return
		}
		streaming.Serve(w, r, i.Primary)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; media-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	q := r.URL.Query()
	id := q.Get("parent")
	v := view{AccountUser: a.sessionUser, Title: "Your Media Library", Cast: a.Cast, CastBase: a.CastBase, Music: a.Music, SearchAction: "/browse/"}
	var items []*library.Item
	if id != "" {
		i := x.Items[id]
		if i == nil || len(i.Files) > 0 {
			http.NotFound(w, r)
			return
		}
		v.Title = i.Name
		v.Parent = i.Parent
	}
	if id == "" {
		items = append(items, x.Views...)
	} else {
		for _, i := range x.Items {
			if i.Parent == id {
				items = append(items, i)
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if a == b {
			return items[i].ID < items[j].ID
		}
		return a < b
	})
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	if offset > len(items) {
		offset = len(items)
	}
	end := offset + 60
	if end > len(items) {
		end = len(items)
	}
	link := func(n int) string {
		return "/browse/?" + url.Values{"parent": {id}, "offset": {strconv.Itoa(n)}}.Encode()
	}
	if offset > 0 {
		prev := offset - 60
		if prev < 0 {
			prev = 0
		}
		v.Prev = link(prev)
	}
	if end < len(items) {
		v.Next = link(end)
	}
	for _, i := range items[offset:end] {
		art := ""
		if i.Primary != "" {
			art = "/browse/art/" + i.ID
		}
		if len(i.Files) == 0 {
			icon := ""
			if id == "" {
				switch i.Name {
				case "Movies":
					icon = "film"
				case "TV Shows":
					icon = "tv"
				}
			}
			v.Entries = append(v.Entries, entry{Name: i.Name, Link: "/browse/?parent=" + url.QueryEscape(i.ID), Folder: true, Art: art, Icon: icon})
			continue
		}
		for _, f := range i.Files {
			v.Entries = append(v.Entries, a.videoEntry(i, f, art))
		}
	}
	if a.Music && id == "" && offset == 0 {
		v.Entries = append(v.Entries, entry{Name: "Music", Link: "/browse/music", Folder: true, Icon: "music"})
	}
	v.Home = id == ""
	a.decorateView(x, &v, id)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == "GET" {
		page.ExecuteTemplate(w, "page.html", v)
	}
}

// Isolate the SDK's scheme-upgrade policy from the ordinary library browser.
// This document has no local subresource loads or navigation links. The media
// URL is data passed to the receiver, not a subresource fetched by this page.
func (a *Adapter) castPage(w http.ResponseWriter, r *http.Request, x *library.Index) {
	if !a.Cast {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	if track := q.Get("track"); track != "" {
		if !a.Music || q.Get("item") != "" || q.Get("source") != "" {
			http.NotFound(w, r)
			return
		}
		if x == nil || x.Music == nil {
			http.Error(w, "Music library not ready", 503)
			return
		}
		if subsonic.IsRemoteTrack(track) {
			if a.Remote == nil {
				http.NotFound(w, r)
				return
			}
			t, err := a.Remote.ResolveTrack(r.Context(), track)
			if err != nil {
				http.Error(w, "Remote audio unavailable", http.StatusBadGateway)
				return
			}
			v := castView{Name: t.Title, URL: a.CastBase + a.audioURL(t.ID), MIME: "audio/mp4", Base: a.CastBase, Audio: true, Artist: t.Artist, Album: t.Album}
			v.Art = a.CastBase + "/browse/cast-art/" + t.ID + "?grant=" + url.QueryEscape(a.Credentials.StreamGrantFor("web-audio-art", t.ID, t.ID, time.Now().Add(12*time.Hour)))
			a.renderCast(w, r, v)
			return
		}
		t := x.Music.Tracks[track]
		if t == nil {
			http.NotFound(w, r)
			return
		}
		v := castView{Name: t.Title, URL: a.CastBase + a.audioURL(t.ID), MIME: streaming.MIME(t.Path), Base: a.CastBase, Audio: true, Artist: t.Artist, Album: t.Album, AlbumArtist: t.AlbumArtist, Disc: t.Disc, Number: t.Number}
		if al := x.Music.Albums[t.AlbumID]; al != nil && (al.Cover != "" || al.PictureTrack != nil) {
			v.Art = a.CastBase + "/browse/cast-art/" + al.ID + "?grant=" + url.QueryEscape(a.Credentials.StreamGrantFor("web-audio-art", al.ID, al.ID, time.Now().Add(12*time.Hour)))
		}
		a.renderCast(w, r, v)
		return
	}
	if x == nil || x.Items == nil {
		http.Error(w, "Not ready", 503)
		return
	}
	item, source := q.Get("item"), q.Get("source")
	i := x.Items[item]
	if i == nil {
		http.NotFound(w, r)
		return
	}
	for _, f := range i.Files {
		if library.ID(f) != source {
			continue
		}
		grant := a.Credentials.StreamGrantFor("web", item, source, time.Now().Add(12*time.Hour))
		mediaURL := a.CastBase + "/browse/media/" + item + "/" + source + "?grant=" + url.QueryEscape(grant)
		a.renderCast(w, r, castView{Name: i.Name, URL: mediaURL, MIME: streaming.MIME(f), Base: a.CastBase})
		return
	}
	http.NotFound(w, r)
}

type castView struct {
	Name, URL, MIME, Base, Artist, Album, AlbumArtist, Art string
	Audio                                                  bool
	Disc, Number                                           int
	Script                                                 template.JS
}

func (a *Adapter) renderCast(w http.ResponseWriter, r *http.Request, v castView) {
	hash := sha256.Sum256(senderSource)
	const router = "chrome-extension://pkedcjkdefgpdelpbcmbmeomcjbeemfm"
	csp := "default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "' https://www.gstatic.com " + router + "; connect-src https://*.google.com https://*.gstatic.com " + router + "; frame-src https://*.google.com https://*.gstatic.com " + router + "; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; upgrade-insecure-requests"
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	v.Script = template.JS(senderSource)
	if r.Method == "GET" {
		page.ExecuteTemplate(w, "cast.html", v)
	}
}

func mediaCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Range, Content-Type, Accept-Encoding")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
}

func (a *Adapter) media(w http.ResponseWriter, r *http.Request) {
	// Log arrival, not just completion, since video responses can remain open.
	slog.Debug("web media request started", "method", r.Method, "range_present", r.Header.Get("Range") != "", "origin_present", r.Header.Get("Origin") != "", "grant_present", r.URL.Query().Get("grant") != "")
	// Scoped bearer URL, not a cookie or account credential. No credentialed CORS.
	if a.sessionUser == "" {
		mediaCORS(w)
	}
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/browse/media/"), "/")
	if len(p) != 2 {
		http.NotFound(w, r)
		return
	}
	if a.sessionUser == "" && !a.Credentials.ValidStreamGrantFor("web", r.URL.Query().Get("grant"), p[0], p[1], time.Now()) {
		http.Error(w, "Unauthorized", 401)
		return
	}
	x := a.Store.Load()
	if x == nil || x.Items == nil {
		http.Error(w, "Not ready", 503)
		return
	}
	i := x.Items[p[0]]
	if i != nil {
		for _, f := range i.Files {
			if library.ID(f) == p[1] {
				slog.Debug("web media grant accepted", "method", r.Method, "content_type", streaming.MIME(f))
				streaming.Serve(w, r, f)
				return
			}
		}
	}
	http.NotFound(w, r)
}
