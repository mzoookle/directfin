package invidious

import (
	"context"
	"crypto/rand"
	"directfin/internal/invidiousaccount"
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// WebPlayable contains only display metadata and a same-account opaque grant.
// Never return the upstream URL or the API listener's bearer grant.
type WebPlayable struct {
	WebVideo
	Token, Quality string
	ChannelID      string
	DASH           bool
}

type webMediaGrant struct {
	Path, Query, UserID string
	Expires             int64
}

func (a *Adapter) webPlaybackReady() bool {
	return a.auth != nil && a.grants != nil && a.public != nil && a.origin != nil && a.mediaClient != nil
}

func (a *Adapter) sealWebMedia(u *url.URL, userID string) (string, error) {
	raw, err := json.Marshal(webMediaGrant{u.Path, u.RawQuery, userID, time.Now().Add(grantTTL).Unix()})
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.grants.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, a.playbackAAD("directfin-web-video-v1"))), nil
}

func (a *Adapter) openWebMedia(token, userID string) (*url.URL, bool) {
	if !a.webPlaybackReady() || !userIDPattern.MatchString(userID) || len(token) > 16000 {
		return nil, false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	n := a.grants.NonceSize()
	if err != nil || len(b) < n+a.grants.Overhead() {
		return nil, false
	}
	raw, err := a.grants.Open(nil, b[:n], b[n:], a.playbackAAD("directfin-web-video-v1"))
	if err != nil {
		return nil, false
	}
	var g webMediaGrant
	if json.Unmarshal(raw, &g) != nil || g.UserID != userID || g.Expires <= time.Now().Unix() || !mediaPath(g.Path) || g.Query == "" || len(g.Query) > maxMediaQuery {
		return nil, false
	}
	return &url.URL{Path: g.Path, RawQuery: g.Query}, true
}

// WebPlayback selects adaptive MP4 and/or a muxed MP4 from a fixed metadata endpoint. The
// caller must resolve a current Web session and check YouTube permission first.
func (a *Adapter) WebPlayback(ctx context.Context, id, userID string) (WebPlayable, int) {
	v, _, status := a.webPlayback(ctx, id, userID)
	return v, status
}

func (a *Adapter) webPlayback(ctx context.Context, id, userID string) (WebPlayable, []byte, int) {
	if !a.webPlaybackReady() {
		return WebPlayable{}, nil, 503
	}
	if !webVideoID(id) || !videoPath.MatchString("/api/v1/videos/"+id) || !userIDPattern.MatchString(userID) {
		return WebPlayable{}, nil, 400
	}
	path := "/api/v1/videos/" + id
	body, _, status := a.webFetch(ctx, path, "local=true", false)
	if status != 200 {
		return WebPlayable{}, nil, status
	}
	var v struct {
		ID       string          `json:"videoId"`
		Title    string          `json:"title"`
		Author   string          `json:"author"`
		AuthorID string          `json:"authorId"`
		Listed   *bool           `json:"isListed"`
		Private  bool            `json:"isPrivate"`
		Unlisted bool            `json:"isUnlisted"`
		Live     bool            `json:"liveNow"`
		Upcoming bool            `json:"isUpcoming"`
		Length   int             `json:"lengthSeconds"`
		Adaptive json.RawMessage `json:"adaptiveFormats"`
		Formats  []struct {
			URL  string          `json:"url"`
			Type string          `json:"type"`
			Itag json.RawMessage `json:"itag"`
		} `json:"formatStreams"`
	}
	if json.Unmarshal(body, &v) != nil || v.ID != id || strings.TrimSpace(v.Title) == "" || len(v.Title) > 1024 || len(v.Author) > 512 {
		return WebPlayable{}, nil, 502
	}
	if v.Private || v.Unlisted || (v.Listed != nil && !*v.Listed) {
		return WebPlayable{}, nil, 404
	}
	if v.Live || v.Upcoming {
		return WebPlayable{}, nil, 422
	}
	base := *a.origin
	base.Path = path
	var adaptive []json.RawMessage
	var rows []webAdaptiveFormat
	if json.Unmarshal(v.Adaptive, &adaptive) == nil && len(adaptive) <= 256 {
		for _, raw := range adaptive {
			var row webAdaptiveFormat
			if json.Unmarshal(raw, &row) == nil {
				rows = append(rows, row)
			}
		}
	}
	manifest := a.buildWebDASH(rows, v.Length, &base, userID)
	result := WebPlayable{WebVideo: WebVideo{id, v.Title, v.Author}, DASH: len(manifest) > 0}
	if invidiousaccount.ValidChannel(v.AuthorID) && !invidiousaccount.LocalArtist(v.AuthorID) {
		result.ChannelID = v.AuthorID
	}
	// Known progressive H.264/AAC itags only. Prefer 720p, fall back to 360p.
	for _, wanted := range []string{"22", "18"} {
		for _, f := range v.Formats {
			if string(f.Itag) != wanted && string(f.Itag) != `"`+wanted+`"` {
				continue
			}
			typ, _, err := mime.ParseMediaType(f.Type)
			if err != nil || typ != "video/mp4" {
				continue
			}
			u, err := a.approved(f.URL, &base)
			if err != nil || !mediaPath(u.Path) || u.RawQuery == "" {
				continue
			}
			token, err := a.sealWebMedia(u, userID)
			if err != nil {
				return WebPlayable{}, nil, 503
			}
			quality := "360p"
			if wanted == "22" {
				quality = "720p"
			}
			result.Token, result.Quality = token, quality
			return result, manifest, 200
		}
	}
	if result.DASH {
		return result, manifest, 200
	}
	return WebPlayable{}, nil, 422
}

// WebStream is reachable only through the authenticated Web router. Its grant
// cannot authorize the external Videre listener, nor another account.
func (a *Adapter) WebStream(w http.ResponseWriter, r *http.Request, userID string, recheck func() bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		fail(w, 405, "method not allowed")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || r.URL.RawPath != "" || len(r.URL.RawQuery) > 17000 || len(q) != 1 || len(q["df"]) != 1 {
		fail(w, 400, "invalid media request")
		return
	}
	u, ok := a.openWebMedia(q.Get("df"), userID)
	if !ok || recheck == nil {
		fail(w, 401, "invalid or expired web media grant")
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	a.serveMediaResponse(w, r, u, recheck)
}
