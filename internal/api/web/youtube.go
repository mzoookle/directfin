package web

import (
	"directfin/internal/api/invidious"
	"directfin/internal/identity"
	"directfin/internal/invidiousaccount"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const youtubeRoot = "/browse/youtube/"

// Reuse the standard browser view and template; only the result body differs.
type youtubeView struct {
	view
	Videos                                                              []invidious.WebVideo
	Watch                                                               *invidious.WebPlayable
	SponsorBlockEnabled                                                 bool
	HistoryView                                                         string
	HistoryEnabled, HistoryPage                                         bool
	ProgressReady                                                       bool
	ProgressPositionMS                                                  int64
	WatchLaterEnabled, WatchLaterPage, WatchLaterReady, WatchLaterSaved bool
	WatchLaterEntries                                                   []invidiousaccount.Entry
	SubscriptionsEnabled, SubscriptionsPage, LatestPage, Subscribed     bool
	Subscriptions                                                       []invidiousaccount.Subscription
	PlaylistsEnabled, PlaylistsPage                                     bool
	Playlists                                                           []invidiousaccount.Playlist
	Playlist                                                            *invidiousaccount.Playlist
}

// EnableYoutube is startup-only. Do not expose this capability outside the
// existing multiuser browser's authenticated routing boundary.
func EnableYoutube(h http.Handler, a *invidious.Adapter) error {
	b, ok := h.(*multiuserBrowser)
	if !ok || a == nil || b.youtube != nil {
		return errors.New("YouTube Web requires a multiuser browser and Invidious adapter")
	}
	sb, err := newSponsorBlock(os.Getenv(sponsorBlockEnv))
	if err != nil {
		return err
	}
	b.sponsorBlock = sb
	b.youtube = a
	return nil
}

func (b *multiuserBrowser) serveYoutube(w http.ResponseWriter, r *http.Request, nav view, userID string) {
	if r.URL.Path == youtubeRoot+"watch_later" {
		b.serveYoutubeWatchLater(w, r)
		return
	}
	if r.URL.Path == youtubeRoot+"playlists" {
		b.serveYoutubePlaylists(w, r)
		return
	}
	if r.URL.Path == youtubeRoot+"subscriptions" {
		b.serveYoutubeSubscriptions(w, r)
		return
	}
	if r.URL.Path == youtubeRoot+"history" {
		b.serveYoutubeHistory(w, r)
		return
	}
	if r.URL.Path == youtubeRoot+"stream" {
		b.youtube.WebStream(w, r, userID, func() bool { return b.youtubeRecheck(w, r) })
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.URL.RawPath != "" || len(r.URL.RawQuery) > 2048 {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Invalid parameters", 400)
		return
	}
	if r.URL.Path == youtubeRoot+"sponsorblock" {
		b.serveYoutubeSponsorBlock(w, r, q)
		return
	}
	if r.URL.Path == youtubeRoot+"captions" {
		b.serveYoutubeCaptions(w, r, q)
		return
	}
	if r.URL.Path == youtubeRoot+"sponsorblock.js" || r.URL.Path == youtubeRoot+"captions.js" || r.URL.Path == youtubeRoot+"dash.js" || r.URL.Path == youtubeRoot+"player.js" || r.URL.Path == youtubeRoot+"player.css" || r.URL.Path == youtubeRoot+"history.js" || r.URL.Path == youtubeRoot+"watch-later.js" {
		if len(q) != 0 {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		serveYoutubeAsset(w, r)
		return
	}
	if r.URL.Path == youtubeRoot+"manifest" {
		if len(q) != 1 || len(q["v"]) != 1 || q.Get("v") == "" {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		if !youtubeDashAvailable() {
			http.NotFound(w, r)
			return
		}
		body, status := b.youtube.WebDASH(r.Context(), q.Get("v"), userID)
		if !b.youtubeRecheck(w, r) {
			return
		}
		if status != 200 {
			http.Error(w, "DASH unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/dash+xml")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		_, _ = w.Write(body)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, youtubeRoot+"thumbnail/"); ok {
		if len(q) != 0 {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		body, typ, status := b.youtube.WebThumbnail(r.Context(), id)
		if status != 200 {
			http.Error(w, "Thumbnail unavailable", status)
			return
		}
		// Recheck after the potentially slow upstream fetch, before disclosure.
		if !b.youtubeRecheck(w, r) {
			return
		}
		w.Header().Set("Content-Type", typ)
		_, _ = w.Write(body)
		return
	}
	if r.URL.Path != youtubeRoot {
		http.NotFound(w, r)
		return
	}
	for k, v := range q {
		if (k != "q" && k != "page" && k != "v" && k != "history" && k != "subscriptions" && k != "latest" && k != "playlists" && k != "playlist" && k != "watch_later") || len(v) != 1 {
			http.Error(w, "Invalid parameters", 400)
			return
		}
	}
	term := strings.TrimSpace(q.Get("q"))
	p := 1
	if q.Has("page") {
		p, err = strconv.Atoi(q.Get("page"))
		if err != nil || p < 1 || p > 150 || (p > 100 && !q.Has("history")) {
			http.Error(w, "Invalid page", 400)
			return
		}
	}
	v := youtubeView{view: nav, HistoryEnabled: b.youtube.WebHistoryEnabled(), SubscriptionsEnabled: b.youtube.WebSubscriptionsEnabled(), PlaylistsEnabled: b.youtube.WebPlaylistsEnabled(), WatchLaterEnabled: b.youtube.WebPlaylistsEnabled()}
	v.Search = term
	responseStatus := http.StatusOK
	if q.Has("watch_later") {
		if !v.WatchLaterEnabled {
			http.NotFound(w, r)
			return
		}
		if !validWatchLaterPage(q) {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		if !b.loadYoutubeWatchLater(w, r, &v, p) {
			return
		}
	} else if q.Has("playlists") || q.Has("playlist") {
		if !v.PlaylistsEnabled {
			http.NotFound(w, r)
			return
		}
		if q.Has("q") || q.Has("v") || q.Has("history") || q.Has("latest") || q.Has("subscriptions") || (q.Has("playlist") && q.Has("playlists")) || (q.Has("playlists") && q.Get("playlists") != "1") || (q.Has("playlist") && !invidiousaccount.ValidPlaylistID(q.Get("playlist"))) {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		v.PlaylistsPage = true
		if !b.loadYoutubePlaylists(w, r, &v, q.Get("playlist"), p) {
			return
		}
	} else if q.Has("subscriptions") || q.Has("latest") {
		if !v.SubscriptionsEnabled {
			http.NotFound(w, r)
			return
		}
		if q.Has("q") || q.Has("v") || q.Has("history") || (q.Has("subscriptions") && q.Has("latest")) || (q.Has("subscriptions") && q.Get("subscriptions") != "1") || (q.Has("latest") && q.Get("latest") != "1") {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		if q.Has("subscriptions") {
			v.SubscriptionsPage = true
			v.Title = "YouTube Subscriptions"
			if !b.loadYoutubeSubscriptions(w, r, &v, p) {
				return
			}
		} else {
			v.LatestPage = true
			v.Title = "Latest uploads"
			if !b.loadYoutubeLatest(w, r, &v, p) {
				return
			}
		}
	} else if q.Has("history") {
		if !v.HistoryEnabled {
			http.NotFound(w, r)
			return
		}
		v.HistoryView = q.Get("history")
		if v.HistoryView == "1" {
			v.HistoryView = invidiousaccount.HistoryCombined
		}
		if !invidiousaccount.ValidHistoryView(v.HistoryView) || q.Has("q") || q.Has("v") {
			http.Error(w, "Invalid parameters", 400)
			return
		}
		v.HistoryPage = true
		v.Title = "YouTube History"
		if !b.loadYoutubeHistory(w, r, &v, p) {
			return
		}
	} else if q.Has("v") {
		if len(q) != 1 || q.Get("v") == "" {
			http.Error(w, "Invalid video request", 400)
			return
		}
		watch, status := b.youtube.WebPlayback(r.Context(), q.Get("v"), userID)
		if !b.youtubeRecheck(w, r) {
			return
		}
		if status == 200 {
			watch.DASH = watch.DASH && youtubeDashAvailable()
			if !watch.DASH && watch.Token == "" {
				status = 422
			}
		}
		if status != 200 {
			responseStatus = status
			switch status {
			case 422:
				v.Notice = "No compatible video stream. Try another video or verify the DASH bundle is installed."
			case 429, 503:
				v.Notice = "YouTube is temporarily busy. Reload to retry."
			default:
				v.Notice = "Video unavailable. Try another video."
			}
		} else {
			v.Watch = &watch
			v.SponsorBlockEnabled = b.sponsorBlock != nil
			if v.WatchLaterEnabled {
				rows, err := b.auth.YoutubePlaylists(r, invidiousaccount.PlaylistChange{Op: "get", WatchLater: true})
				if err == nil && len(rows) == 1 {
					v.WatchLaterReady = true
					for _, entry := range rows[0].Entries {
						if entry.VideoID == watch.ID {
							v.WatchLaterSaved = true
							break
						}
					}
				}
				if !b.youtubeRecheck(w, r) {
					return
				}
			}
			if v.HistoryEnabled {
				progress, err := b.auth.YoutubeProgress(r, "progress-get", watch.ID, invidiousaccount.Progress{})
				if err == nil {
					v.ProgressReady = true
					v.ProgressPositionMS = progress.PositionMS
				}
				if !b.youtubeRecheck(w, r) {
					return
				}
			}
			if v.PlaylistsEnabled {
				rows, err := b.auth.YoutubePlaylists(r, invidiousaccount.PlaylistChange{Op: "list"})
				if err != nil {
					youtubePlaylistsError(w, err)
					return
				}
				v.Playlists = rows
			}
			if v.SubscriptionsEnabled && watch.ChannelID != "" {
				subs, err := b.auth.YoutubeSubscriptions(r, "list", invidiousaccount.Subscription{})
				if err != nil {
					youtubeSubscriptionsError(w, err)
					return
				}
				for _, sub := range subs {
					if sub.AuthorID == watch.ChannelID {
						v.Subscribed = true
						break
					}
				}
			}
		}
	} else if term != "" {
		rows, status := b.youtube.WebSearch(r.Context(), term, p)
		if status != 200 {
			http.Error(w, "YouTube search unavailable", status)
			return
		}
		if !b.youtubeRecheck(w, r) {
			return
		}
		v.Videos = rows
		if len(rows) == 0 {
			v.Notice = "No videos found."
		}
		link := func(n int) string {
			return youtubeRoot + "?" + url.Values{"q": {term}, "page": {strconv.Itoa(n)}}.Encode()
		}
		if p > 1 {
			v.Prev = link(p - 1)
		}
		if p < 100 && len(rows) > 0 {
			v.Next = link(p + 1)
		}
	}
	if len(q) == 0 && v.SubscriptionsEnabled {
		v.LatestPage = true
		v.Title = "Latest uploads"
		if !b.loadYoutubeLatest(w, r, &v, 1) {
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; media-src 'self' blob:; script-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if responseStatus != http.StatusOK {
		w.WriteHeader(responseStatus)
	}
	_ = page.ExecuteTemplate(w, "page.html", v)
}

func (b *multiuserBrowser) youtubeRecheck(w http.ResponseWriter, r *http.Request) bool {
	allowed, err := b.auth.YoutubeAccess(r)
	if err != nil {
		status := 503
		if errors.Is(err, identity.ErrUnauthorized) {
			status = 401
		} else if errors.Is(err, identity.ErrBusy) {
			status = 429
			w.Header().Set("Retry-After", "2")
		}
		http.Error(w, "Authorization unavailable", status)
		return false
	}
	if !allowed {
		http.Error(w, "Forbidden", 403)
		return false
	}
	return true
}
