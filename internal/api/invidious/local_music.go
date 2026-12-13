package invidious

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Reserve a small, versioned namespace of 11-character client-compatible IDs.
// B is not a canonical final character of a base64url-encoded 64-bit YouTube ID.
// Never fall through to a remote video on a reserved local track lookup.
var localTrackPattern = regexp.MustCompile(`^df[A-Za-z0-9_-]{8}B$`)

const localGrantAAD = "directfin-local-music-v2"

func LocalTrackID(id string) string {
	h := sha256.Sum256([]byte("directfin-local-track-v1\x00" + id))
	return "df" + base64.RawURLEncoding.EncodeToString(h[:6]) + "B"
}

type LocalMusicAuthorizer interface {
	LocalMusicAllowed(context.Context, GrantSubject) int
}

type localMusic struct {
	store           *library.Store
	auth            LocalMusicAuthorizer
	mu              sync.Mutex
	snapshot        *library.Music
	ids             map[string]string
	artists, albums map[string]string
}

// EnableLocalMusic is startup-only. Preview keys can never access the local library.
func (a *Adapter) EnableLocalMusic(store *library.Store) error {
	auth, ok := a.auth.(LocalMusicAuthorizer)
	if !ok || a.public == nil || a.grants == nil || store == nil || a.local != nil {
		return errors.New("local Invidious music requires multiuser authorization and a public origin")
	}
	a.local = &localMusic{store: store, auth: auth}
	return nil
}

func localTrackIDs(tracks map[string]*library.Track, idFor func(string) string) map[string]string {
	ids := make(map[string]string, len(tracks))
	for id, t := range tracks {
		if id == "" || t == nil || t.ID != id {
			continue
		}
		alias := idFor(id)
		if _, exists := ids[alias]; exists {
			ids[alias] = ""
		} else {
			ids[alias] = id
		}
	}
	return ids
}
func (m *localMusic) view() (*localView, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	x := m.store.Load()
	if x == nil || x.Music == nil {
		m.snapshot = nil
		m.ids, m.artists, m.albums = nil, nil, nil
		return nil, 503
	}
	if x.Music != m.snapshot {
		m.ids = localTrackIDs(x.Music.Tracks, LocalTrackID)
		m.artists = entityIDs(x.Music.Artists, LocalArtistID, func(a *library.Artist) string {
			if a == nil {
				return ""
			}
			return a.ID
		})
		m.albums = entityIDs(x.Music.Albums, LocalAlbumID, func(a *library.Album) string {
			if a == nil {
				return ""
			}
			return a.ID
		})
		m.snapshot = x.Music
	}
	return &localView{x.Music, m.ids, m.artists, m.albums}, 0
}
func (m *localMusic) track(id string) (*library.Track, int) {
	v, status := m.view()
	if status != 0 {
		return nil, status
	}
	if t := v.music.Tracks[v.tracks[id]]; t != nil && v.tracks[id] != "" {
		return t, 0
	}
	return nil, 404
}

// Use actual file extensions, not a claimed YouTube codec or an invented DASH
// byte index. These are direct audio resources; client support is independent.
func localAudioFormat(path string) (typ, container string) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return "audio/mpeg", "mp3"
	case ".flac":
		return "audio/flac", "flac"
	case ".m4a":
		return "audio/mp4", "mp4"
	case ".ogg", ".opus":
		return "audio/ogg", "ogg"
	case ".wav":
		return "audio/wav", "wav"
	}
	return "", ""
}
func (a *Adapter) localAllowed(r *http.Request, subject GrantSubject) int {
	select {
	case a.authSlots <- struct{}{}:
		defer func() { <-a.authSlots }()
	default:
		return 429
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	status := a.local.auth.LocalMusicAllowed(ctx, subject)
	if status == 0 && ctx.Err() != nil {
		return 503
	}
	return status
}

type localGrant struct {
	ID, TrackID             string
	Size, Modified, Expires int64
	Subject                 GrantSubject
}

func (a *Adapter) sealLocal(t *library.Track, subject GrantSubject) (string, error) {
	raw, err := json.Marshal(localGrant{ID: LocalTrackID(t.ID), TrackID: t.ID, Size: t.Size, Modified: t.Modified, Expires: time.Now().Add(grantTTL).Unix(), Subject: subject})
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.grants.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, a.playbackAAD(localGrantAAD)))
	u := *a.public
	u.Path = "/videoplayback"
	u.RawQuery = "dfl=" + token
	return u.String(), nil
}
func (a *Adapter) openLocal(token string) (localGrant, error) {
	invalid := errors.New("invalid or expired local grant")
	var g localGrant
	if len(token) > 4096 {
		return g, invalid
	}
	b, e := base64.RawURLEncoding.DecodeString(token)
	n := a.grants.NonceSize()
	if e != nil || len(b) < n+a.grants.Overhead() {
		return g, invalid
	}
	raw, e := a.grants.Open(nil, b[:n], b[n:], a.playbackAAD(localGrantAAD))
	if e != nil || json.Unmarshal(raw, &g) != nil || !g.Subject.valid() || g.TrackID == "" || g.ID != LocalTrackID(g.TrackID) || g.Size <= 0 || g.Expires <= time.Now().Unix() {
		return localGrant{}, invalid
	}
	return g, nil
}
func (a *Adapter) serveLocalMetadata(w http.ResponseWriter, r *http.Request, subject GrantSubject, id string) {
	if status := a.localAllowed(r, subject); status != 0 {
		authFailure(w, status)
		return
	}
	view, status := a.local.view()
	if status != 0 {
		fail(w, status, "local track unavailable")
		return
	}
	t := view.music.Tracks[view.tracks[id]]
	if !view.playable(t) {
		fail(w, 404, "unsupported local audio")
		return
	}
	typ, container := localAudioFormat(t.Path)
	stream, err := a.sealLocal(t, subject)
	if err != nil {
		fail(w, 503, "local playback unavailable")
		return
	}
	// Use a source-bound, non-public listing. Do not claim this local recording
	// is a public YouTube upload or supply fictitious artist or album identifiers.
	format := map[string]any{"url": stream, "itag": "900", "type": typ, "container": container, "clen": strconv.FormatInt(t.Size, 10), "lmt": strconv.FormatInt(t.Modified/1000, 10), "projectionType": "RECTANGULAR"}
	if typ == "audio/mp4" {
		format["itag"] = "140"
	}
	if t.BitRate > 0 {
		format["bitrate"] = strconv.FormatInt(int64(t.BitRate)*1000, 10)
	}
	v := view.trackRow(t)
	v["formatStreams"] = []any{}
	v["adaptiveFormats"] = []any{format}
	if related, status := a.localRecommendations(r, subject, view, t); status != 0 {
		authFailure(w, status)
		return
	} else if related != nil {
		v["recommendedVideos"] = related
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func (a *Adapter) serveLocalMedia(w http.ResponseWriter, r *http.Request) {
	if a.local == nil {
		fail(w, 404, "local music disabled")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		fail(w, 405, "method not allowed")
		return
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil || r.URL.RawPath != "" || len(r.URL.RawQuery) > 5000 || len(q["dfl"]) != 1 {
		fail(w, 400, "invalid local media request")
		return
	}
	for k, v := range q {
		if k != "dfl" && (k != "local" || len(v) != 1 || v[0] != "true") {
			fail(w, 400, "invalid local media request")
			return
		}
	}
	g, e := a.openLocal(q.Get("dfl"))
	if e != nil {
		fail(w, 401, "invalid or expired local grant")
		return
	}
	if status := a.authorizeGrant(r, g.Subject); status != 0 {
		authFailure(w, status)
		return
	}
	if status := a.localAllowed(r, g.Subject); status != 0 {
		authFailure(w, status)
		return
	}
	ranges := r.Header.Values("Range")
	if len(ranges) > 1 || (len(ranges) == 1 && !rangePattern.MatchString(ranges[0])) {
		fail(w, 400, "unsupported byte range")
		return
	}
	select {
	case a.mediaSlots <- struct{}{}:
		defer func() { <-a.mediaSlots }()
	default:
		fail(w, 503, "media busy")
		return
	}
	t, status := a.local.track(g.ID)
	if status != 0 {
		fail(w, status, "local track unavailable")
		return
	}
	if t.ID != g.TrackID || t.Size != g.Size || t.Modified != g.Modified {
		fail(w, 404, "local track changed")
		return
	}
	typ, _ := localAudioFormat(t.Path)
	if typ == "" {
		fail(w, 404, "unsupported local audio")
		return
	}
	f, e := streaming.OpenRegular(t.Path)
	if e != nil {
		fail(w, 404, "local track unavailable")
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Size() != g.Size || st.ModTime().UnixNano() != g.Modified {
		fail(w, 404, "local track changed")
		return
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "audio", st.ModTime(), f)
}
